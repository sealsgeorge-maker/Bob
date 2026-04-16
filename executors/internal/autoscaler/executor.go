package autoscaler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	fleetingprovider "gitlab.com/gitlab-org/fleeting/fleeting/provider"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
	"gitlab.com/gitlab-org/gitlab-runner/session/terminal"
	"gitlab.com/gitlab-org/gitlab-runner/steps"
)

var (
	_ terminal.InteractiveTerminal = (*executor)(nil)
	_ steps.Connector              = (*executor)(nil)
)

type executor struct {
	common.Executor

	provider *provider
	build    *common.Build
	config   common.RunnerConfig
}

func (e *executor) Prepare(options common.ExecutorPrepareOptions) (err error) {
	e.build = options.Build
	e.config = *options.Config

	e.build.Log().Infoln("Preparing instance...")

	acqRef, ok := options.Build.ExecutorData.(*acquisitionRef)
	if !ok {
		return fmt.Errorf("no acquisition ref data")
	}

	// Store build reference on acquisitionRef so Release can access it
	acqRef.build = options.Build

	// Check for resume path
	resumeKey := getResumeKey(options.Build)
	if resumeKey != "" {
		// provider.Acquire() generated a key and reserved capacity for it,
		// but the resume path uses the original suspended acquisition key.
		// Unreserve the unused key before entering the resume flow.
		if scaler := e.provider.getRunnerTaskscaler(options.Config); scaler != nil {
			scaler.Unreserve(acqRef.key)
		}
		return e.prepareResume(options, acqRef, resumeKey)
	}

	// Validate suspension requirements
	if err := e.validateSuspension(options); err != nil {
		return err
	}

	// if we already have an acquisition just retry preparing it
	if acqRef.acq != nil {
		return e.Executor.Prepare(options)
	}

	ctx, cancel := acquireContext(options.Context, options.Config)
	defer cancel()

	acq, err := e.provider.getRunnerTaskscaler(options.Config).Acquire(ctx, acqRef.key)
	if err != nil {
		// Check if the error is due to the context timeout
		if errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("unable to acquire instance within the configured timeout of %s: %w", acquisitionTimeout(options.Config), err)
		}

		return fmt.Errorf("unable to acquire instance: %w", err)
	}

	e.build.Log().WithField("key", acqRef.key).Trace("Acquired capacity...")

	acqRef.acq = acq

	return e.Executor.Prepare(options)
}

func (e *executor) prepareResume(options common.ExecutorPrepareOptions, acqRef *acquisitionRef, resumeKeyStr string) error {
	rk, executorFields, err := ParseAutoscalerResumeKey(resumeKeyStr)
	if err != nil {
		return fmt.Errorf("parsing resume key: %w", err)
	}

	if rk.RunnerID != options.Config.ID {
		return fmt.Errorf("resume key was not issued by this runner")
	}
	if rk.SystemID != options.Config.GetSystemID() {
		return fmt.Errorf("resume key was not issued by this machine")
	}

	scaler := e.provider.getRunnerTaskscaler(options.Config)
	if scaler == nil {
		return fmt.Errorf("taskscaler not initialized — cannot resume")
	}
	if !scaler.HasCapability(fleetingprovider.CapabilitySuspendResume) {
		return fmt.Errorf("resume requested but the underlying provider does not support suspend/resume")
	}

	ctx, cancel := acquireContext(options.Context, options.Config)
	defer cancel()

	acq, err := scaler.Resume(ctx, rk.AcquisitionKey)
	if err != nil {
		return fmt.Errorf("resuming acquisition: %w", err)
	}

	acqRef.acq = acq
	acqRef.key = rk.AcquisitionKey

	e.build.Log().WithField("key", rk.AcquisitionKey).Info("Resumed suspended instance")
	options.Build.SkipGitFetch = true

	// Inner Prepare first — establishes connections (e.g., Docker client)
	if err := e.Executor.Prepare(options); err != nil {
		scaler.Release(rk.AcquisitionKey)
		return err
	}

	// Then let inner executor restore its workload with typed data
	if se, ok := e.Executor.(common.SuspendableExecutor); ok {
		execData, err := se.UnmarshalResumeData(executorFields)
		if err != nil {
			scaler.Release(rk.AcquisitionKey)
			return fmt.Errorf("unmarshaling executor resume data: %w", err)
		}
		resumeCtx, resumeCancel := context.WithTimeout(ctx, 30*time.Second)
		defer resumeCancel()
		if err := se.Resume(resumeCtx, execData); err != nil {
			scaler.Release(rk.AcquisitionKey)
			return fmt.Errorf("executor resume failed: %w", err)
		}
	}

	return nil
}

func (e *executor) validateSuspension(options common.ExecutorPrepareOptions) error {
	build := options.Build
	if !build.IsFeatureFlagOn(featureflags.SuspendableEnvironments) {
		return nil
	}

	wantsSuspend := build.Job.SuspendOptions.SuspendOnSuccess || build.Job.SuspendOptions.SuspendOnFailure
	if !wantsSuspend {
		return nil
	}

	scaler := e.provider.getRunnerTaskscaler(options.Config)
	if scaler == nil {
		return fmt.Errorf("taskscaler not initialized — cannot validate suspension capability")
	}
	if !scaler.HasCapability(fleetingprovider.CapabilitySuspendResume) {
		return fmt.Errorf("job requests suspension but the underlying provider does not support it")
	}

	return nil
}

func (e *executor) Finish(err error) {
	if acqRef, ok := e.build.ExecutorData.(*acquisitionRef); ok {
		if shouldSuspend(e.build, e.build.CurrentState()) && acqRef.acq != nil && e.build.Trace != nil {
			e.handleSuspend(acqRef)
		}
	}
	e.Executor.Finish(err)
}

func (e *executor) handleSuspend(acqRef *acquisitionRef) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var execData common.ExecutorResumeData
	if se, ok := e.Executor.(common.SuspendableExecutor); ok {
		data, err := se.Suspend(ctx)
		if err != nil {
			e.build.Log().WithError(err).Warn("Executor suspend failed")
		}
		execData = data
	}

	e.provider.Suspend(&e.config, acqRef, e.build.Trace, execData)
}

func (e *executor) Cleanup() {
	e.Executor.Cleanup()
}

func (s *executor) Connect(ctx context.Context) (func() (io.ReadWriteCloser, error), error) {
	if connector, ok := s.Executor.(steps.Connector); ok {
		return connector.Connect(ctx)
	}

	return nil, common.ExecutorStepRunnerConnectNotSupported
}

func (e *executor) TerminalConnect() (terminal.Conn, error) {
	if connector, ok := e.Executor.(terminal.InteractiveTerminal); ok {
		return connector.TerminalConnect()
	}

	return nil, errors.New("executor does not have terminal")
}

// acquireContext creates a context with the configured acquisition timeout.
// Used by both Prepare (new instance) and prepareResume (suspended instance).
func acquireContext(parent context.Context, config *common.RunnerConfig) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, acquisitionTimeout(config))
}

// acquisitionTimeout returns the configured instance acquisition timeout,
// defaulting to 15 minutes. Cloud providers can take several minutes to
// provision instances (especially Windows), so this value is intentionally high.
func acquisitionTimeout(config *common.RunnerConfig) time.Duration {
	if config.Autoscaler != nil && config.Autoscaler.InstanceAcquireTimeout > 0 {
		return config.Autoscaler.InstanceAcquireTimeout
	}
	return 15 * time.Minute
}
