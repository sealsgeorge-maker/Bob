package machine

import (
	"context"
	"sync"
	"time"

	"github.com/sirupsen/logrus"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

func (m *machineProvider) Init() {
	logrus.WithField("executor", m.name).Debug("Initializing docker+machine executor provider")
}

// minRecommendedDrainTimeout is the minimum recommended shutdown_timeout when drain is enabled.
// With default concurrency of 3 and typical machine removal time, this allows draining ~15 machines.
const minRecommendedDrainTimeout = 5 * time.Minute

func (m *machineProvider) Shutdown(ctx context.Context, config *common.Config) {
	logger := logrus.WithField("executor", m.name)
	logger.Info("Shutting down docker+machine executor provider")

	if config == nil || config.Machine == nil || config.Machine.ShutdownDrain == nil {
		logger.Info("No shutdown drain config, skipping machine pool drain")
		return
	}

	drainConfig := config.Machine.ShutdownDrain

	if !drainConfig.IsEnabled() {
		logger.Info("Shutdown drain is disabled, skipping machine pool drain")
		return
	}

	shutdownTimeout := config.GetShutdownTimeout()
	logger.WithField("shutdown_timeout", shutdownTimeout).Info("Starting machine pool drain")

	if shutdownTimeout < minRecommendedDrainTimeout {
		logger.WithFields(logrus.Fields{
			"current_timeout":     shutdownTimeout,
			"recommended_minimum": minRecommendedDrainTimeout,
		}).Warn("shutdown_timeout may be too short for draining machines; consider increasing it")
	}

	m.drainMachinePool(ctx, drainConfig, logger)
}

func (m *machineProvider) drainMachinePool(ctx context.Context, config *common.DockerMachineShutdownDrain, logger *logrus.Entry) {
	machines := m.collectAllMachines()

	if len(machines) == 0 {
		logger.Info("No machines to drain")
		return
	}

	logger.WithField("count", len(machines)).Info("Draining machine pool")

	sem := make(chan struct{}, config.GetConcurrency())
	var wg sync.WaitGroup

	var (
		successCount int
		failCount    int
		mu           sync.Mutex
	)

	defer func() {
		wg.Wait()
		m.logDrainResults(logger, successCount, failCount, len(machines))
	}()

	for _, details := range machines {
		select {
		case <-ctx.Done():
			logger.Warn("Drain operation cancelled or timed out")
			return
		case sem <- struct{}{}:
			wg.Go(func() {
				defer func() { <-sem }()

				success := m.drainMachineWithRetry(ctx, details, config, logger)

				mu.Lock()
				if success {
					successCount++
				} else {
					failCount++
				}
				mu.Unlock()
			})
		}
	}
}

func (m *machineProvider) collectAllMachines() []*machineDetails {
	m.lock.RLock()
	defer m.lock.RUnlock()

	machines := make([]*machineDetails, 0, len(m.details))
	for _, details := range m.details {
		machines = append(machines, details)
	}

	return machines
}

func (m *machineProvider) drainMachineWithRetry(
	ctx context.Context,
	details *machineDetails,
	config *common.DockerMachineShutdownDrain,
	logger *logrus.Entry,
) bool {
	machineLogger := logger.WithField("machine", details.Name)
	maxRetries := config.GetMaxRetries()

	// Before issuing our own remove, wait out any operation already in
	// flight on this machine that drain can't safely race with:
	//
	//   - Creating: docker-machine create is mid-flight. Driver state on
	//     disk is incomplete — notably, the regional MIG path writes
	//     ResolvedZone in syncDriverStateFromInstance post-create. If we
	//     issue ForceRemove here, the rm subprocess reads stale Driver
	//     state and constructs a delete URL with the wrong zone — GCP
	//     rejects it, docker-machine rm --force swallows the error, and
	//     the cloud VM is left running.
	//
	//   - Removing: m.remove was already called (typically by Release()
	//     for a MaxBuilds-reached build, or the idle-pool scale-down
	//     loop) and finalizeRemoval is running as a goroutine. We have
	//     no other handle on it; wait for the goroutine to delete the
	//     entry from m.details.
	//
	// Idle / Used / Acquired fall through to the normal drain path —
	// drain controls the lifecycle from this point, no race risk.
	if !m.waitForDrainableState(ctx, details, machineLogger) {
		return false
	}

	// The entry may have been cleared from m.details during the wait —
	// the in-flight removal finished, or the create failed and got
	// cleaned up. Nothing left to do.
	m.lock.RLock()
	_, stillTracked := m.details[details.Name]
	m.lock.RUnlock()
	if !stillTracked {
		machineLogger.Info("Machine drained by in-flight operation")
		return true
	}

	details.Lock()
	details.State = machineStateRemoving
	details.Reason = "shutdown drain"
	details.Unlock()

	for attempt := range maxRetries + 1 {
		err := m.removeMachineForDrain(ctx, details)
		if err == nil {
			m.lock.Lock()
			delete(m.details, details.Name)
			m.lock.Unlock()

			machineLogger.Info("Machine drained successfully")
			m.totalActions.WithLabelValues(actionLabels("removed", details.targets)...).Inc()
			return true
		}

		machineLogger.WithError(err).WithField("attempt", attempt+1).Warn("Failed to drain machine")

		if attempt < maxRetries {
			select {
			case <-ctx.Done():
				machineLogger.Warn("Machine drain cancelled")
				return false
			case <-time.After(config.GetRetryBackoff() * time.Duration(attempt+1)):
			}
		}
	}

	machineLogger.Error("Failed to drain machine after all retries")
	return false
}

// waitForDrainableState blocks until details is no longer in a state
// that has an in-flight goroutine drain can't safely race with —
// specifically Creating (docker-machine create still running, Driver
// state on disk incomplete) or Removing (another path already spawned
// finalizeRemoval). Idle / Used / Acquired are fine to drain directly.
//
// The wait is signalled by the per-operation `inFlight` channel set by
// create() / remove() and closed by the goroutine on exit. Each
// iteration re-reads (state, inFlight) under details.Lock to handle
// chained transitions — e.g. a create that fails and falls through to
// remove replaces inFlight while drain is still waiting on the create
// channel; on wake, drain observes state=Removing and selects on the
// new channel.
//
// Returns true once the entry has left the in-flight states (or has
// been cleared from m.details entirely, in the Removing case).
// Returns false if ctx expires first; drain summary then counts the
// machine as failed so the operator sees the leak.
//
// No metric emitted here. If we fall through to the normal drain path,
// that path emits `removed` on success. If the entry was cleared by an
// in-flight finalizeRemoval, that goroutine already emitted `removed`.
// No double-count either way.
func (m *machineProvider) waitForDrainableState(
	ctx context.Context,
	details *machineDetails,
	logger *logrus.Entry,
) bool {
	isTransient := func(s machineState) bool {
		return s == machineStateCreating || s == machineStateRemoving
	}

	logged := false
	for {
		m.lock.RLock()
		_, stillTracked := m.details[details.Name]
		m.lock.RUnlock()
		if !stillTracked {
			return true
		}

		details.Lock()
		state := details.State
		done := details.inFlight
		details.Unlock()

		if !isTransient(state) {
			return true
		}

		if !logged {
			logger.WithField("state", state).
				Info("Waiting for in-flight operation to settle before draining machine")
			logged = true
		}

		// Transient state but no completion channel — entry pre-dates
		// the inFlight field (e.g. loaded from disk on startup) or an
		// older code path missed setting it. No signal to wait on;
		// treat as drainable so we don't block on it forever.
		if done == nil {
			logger.WithField("state", state).
				Warn("Transient state without completion signal; proceeding with drain")
			return true
		}

		select {
		case <-done:
			// Op finished. Loop to re-read state — a new in-flight op
			// (e.g. create→remove handoff) may have started.
		case <-ctx.Done():
			logger.WithField("state", state).
				Warn("In-flight operation did not settle before shutdown timeout; cloud VM may still exist")
			return false
		}
	}
}

func (m *machineProvider) removeMachineForDrain(ctx context.Context, details *machineDetails) error {
	existCtx, existCancel := context.WithTimeout(ctx, machineExistCommandTimeout)
	defer existCancel()

	if !m.machine.Exist(existCtx, details.Name) {
		return nil
	}

	removeCtx, removeCancel := context.WithTimeout(ctx, machineRemoveCommandTimeout)
	defer removeCancel()

	return m.machine.ForceRemove(removeCtx, details.Name)
}

func (m *machineProvider) logDrainResults(logger *logrus.Entry, success, failed, total int) {
	logger.WithFields(logrus.Fields{
		"success": success,
		"failed":  failed,
		"total":   total,
	}).Info("Machine pool drain completed")
}
