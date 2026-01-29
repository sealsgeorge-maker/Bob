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

	drainCtx := ctx
	if drainConfig.GetTimeout() > 0 {
		var cancelFn context.CancelFunc
		drainCtx, cancelFn = context.WithTimeout(ctx, drainConfig.GetTimeout())
		defer cancelFn()
	}

	m.drainMachinePool(drainCtx, drainConfig, logger)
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

	for _, details := range machines {
		select {
		case <-ctx.Done():
			logger.Warn("Drain operation cancelled or timed out")
			wg.Wait()
			m.logDrainResults(logger, successCount, failCount, len(machines))
			return
		case sem <- struct{}{}:
			wg.Add(1)
			go func(d *machineDetails) {
				defer wg.Done()
				defer func() { <-sem }()

				success := m.drainMachineWithRetry(ctx, d, config, logger)

				mu.Lock()
				if success {
					successCount++
				} else {
					failCount++
				}
				mu.Unlock()
			}(details)
		}
	}

	wg.Wait()
	m.logDrainResults(logger, successCount, failCount, len(machines))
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

	details.Lock()
	if details.State == machineStateRemoving {
		details.Unlock()
		machineLogger.Debug("Machine already being removed, skipping")
		return true
	}
	details.State = machineStateRemoving
	details.Reason = "shutdown drain"
	details.Unlock()

	for attempt := 0; attempt <= maxRetries; attempt++ {
		err := m.removeMachineForDrain(ctx, details)
		if err == nil {
			m.lock.Lock()
			delete(m.details, details.Name)
			m.lock.Unlock()

			machineLogger.Info("Machine drained successfully")
			m.totalActions.WithLabelValues("removed").Inc()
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
