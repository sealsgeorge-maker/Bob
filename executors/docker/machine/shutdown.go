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

func (m *machineProvider) Shutdown(ctx context.Context) {
	logger := logrus.WithField("executor", m.name)
	logger.Info("Shutting down docker+machine executor provider")

	m.lock.RLock()
	configs := m.collectDrainConfigs()
	m.lock.RUnlock()

	if len(configs) == 0 {
		logger.Debug("No runners configured, skipping idle pool drain")
		return
	}

	config := m.mergeDrainConfigs(configs)

	if !config.IsEnabled() {
		logger.Debug("Shutdown drain is disabled, skipping idle pool drain")
		return
	}

	drainCtx := ctx
	if config.GetTimeout() > 0 {
		var cancelFn context.CancelFunc
		drainCtx, cancelFn = context.WithTimeout(ctx, config.GetTimeout())
		defer cancelFn()
	}

	m.drainIdlePool(drainCtx, config, logger)
}

func (m *machineProvider) collectDrainConfigs() []*common.DockerMachineShutdownDrain {
	var configs []*common.DockerMachineShutdownDrain
	for _, cfg := range m.drainConfigs {
		configs = append(configs, cfg)
	}
	return configs
}

func (m *machineProvider) mergeDrainConfigs(configs []*common.DockerMachineShutdownDrain) *common.DockerMachineShutdownDrain {
	if len(configs) == 0 {
		return &common.DockerMachineShutdownDrain{}
	}

	if len(configs) == 1 {
		return configs[0]
	}

	result := &common.DockerMachineShutdownDrain{}
	for _, c := range configs {
		if c.IsEnabled() {
			result.Enabled = true
		}
		if c.Concurrency > result.Concurrency {
			result.Concurrency = c.Concurrency
		}
		if c.MaxRetries > result.MaxRetries {
			result.MaxRetries = c.MaxRetries
		}
		if c.RetryBackoff > result.RetryBackoff {
			result.RetryBackoff = c.RetryBackoff
		}
		if c.Timeout > result.Timeout {
			result.Timeout = c.Timeout
		}
	}

	return result
}

func (m *machineProvider) drainIdlePool(ctx context.Context, config *common.DockerMachineShutdownDrain, logger *logrus.Entry) {
	idleMachines := m.collectIdleMachines()

	if len(idleMachines) == 0 {
		logger.Info("No idle machines to drain")
		return
	}

	logger.WithField("count", len(idleMachines)).Info("Draining idle machine pool")

	sem := make(chan struct{}, config.GetConcurrency())
	var wg sync.WaitGroup

	var (
		successCount int
		failCount    int
		mu           sync.Mutex
	)

	for _, details := range idleMachines {
		select {
		case <-ctx.Done():
			logger.Warn("Drain operation cancelled or timed out")
			wg.Wait()
			m.logDrainResults(logger, successCount, failCount, len(idleMachines))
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
	m.logDrainResults(logger, successCount, failCount, len(idleMachines))
}

func (m *machineProvider) collectIdleMachines() []*machineDetails {
	m.lock.RLock()
	defer m.lock.RUnlock()

	var idleMachines []*machineDetails
	for _, details := range m.details {
		details.Lock()
		state := details.State
		details.Unlock()

		if state == machineStateIdle {
			idleMachines = append(idleMachines, details)
		}
	}

	return idleMachines
}

func (m *machineProvider) drainMachineWithRetry(
	ctx context.Context,
	details *machineDetails,
	config *common.DockerMachineShutdownDrain,
	logger *logrus.Entry,
) bool {
	machineLogger := logger.WithField("machine", details.Name)

	for attempt := 0; attempt <= config.GetMaxRetries(); attempt++ {
		select {
		case <-ctx.Done():
			machineLogger.Warn("Machine drain cancelled")
			return false
		default:
		}

		if attempt > 0 {
			machineLogger.WithField("attempt", attempt+1).Debug("Retrying machine removal")
			select {
			case <-ctx.Done():
				return false
			case <-time.After(config.GetRetryBackoff() * time.Duration(attempt)):
			}
		}

		details.Lock()
		if details.State != machineStateIdle {
			details.Unlock()
			machineLogger.Debug("Machine no longer idle, skipping")
			return true
		}
		details.State = machineStateRemoving
		details.Reason = "shutdown drain"
		details.Unlock()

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

		details.Lock()
		details.State = machineStateIdle
		details.RetryCount++
		details.Unlock()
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

	stopCtx, stopCancel := context.WithTimeout(ctx, machineStopCommandTimeout)
	defer stopCancel()
	_ = m.machine.Stop(stopCtx, details.Name)

	removeCtx, removeCancel := context.WithTimeout(ctx, machineRemoveCommandTimeout)
	defer removeCancel()

	return m.machine.Remove(removeCtx, details.Name)
}

func (m *machineProvider) logDrainResults(logger *logrus.Entry, success, failed, total int) {
	logger.WithFields(logrus.Fields{
		"success": success,
		"failed":  failed,
		"total":   total,
	}).Info("Idle machine pool drain completed")
}
