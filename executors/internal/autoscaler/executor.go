package autoscaler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"time"

	fleetingprovider "gitlab.com/gitlab-org/fleeting/fleeting/provider"
	"gitlab.com/gitlab-org/fleeting/taskscaler"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
	"gitlab.com/gitlab-org/gitlab-runner/session/terminal"
	"gitlab.com/gitlab-org/gitlab-runner/steps"
)

var (
	_ terminal.InteractiveTerminal = (*executor)(nil)
	_ steps.Connector              = (*executor)(nil)
	_ common.StageSkipper          = (*executor)(nil)
	_ common.SuspendableExecutor   = (*executor)(nil)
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

	// Check for resume path
	envKey := getEnvironmentKey(options.Build)
	if envKey != "" {
		// provider.Acquire() generated a key and reserved capacity for it,
		// but the resume path uses the original suspended acquisition key.
		// Unreserve the unused key before entering the resume flow.
		if scaler := e.provider.getRunnerTaskscaler(options.Config); scaler != nil {
			scaler.Unreserve(acqRef.key)
		}
		return e.prepareResume(options, acqRef, envKey)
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

func (e *executor) prepareResume(options common.ExecutorPrepareOptions, acqRef *acquisitionRef, envKeyStr string) error {
	acquisitionKey, executorFields, err := parseEnvironmentKeyForResume(options.Config, envKeyStr)
	if err != nil {
		return &common.BuildError{Inner: err, FailureReason: common.RunnerSystemFailure}
	}

	scaler, err := e.taskscalerForResume(options.Config)
	if err != nil {
		return &common.BuildError{Inner: err, FailureReason: common.RunnerSystemFailure}
	}

	ctx, cancel := acquireContext(options.Context, options.Config)
	defer cancel()

	acq, err := scaler.Resume(ctx, acquisitionKey)
	if err != nil {
		return &common.BuildError{
			Inner:         fmt.Errorf("resuming acquisition: %w", err),
			FailureReason: common.RunnerSystemFailure,
		}
	}

	acqRef.acq = acq
	acqRef.key = acquisitionKey

	e.build.Log().WithField("key", acquisitionKey).Info("Resumed suspended instance")

	// Inner Prepare first: establishes connections (e.g., Docker client)
	if err := e.Executor.Prepare(options); err != nil {
		if suspErr := scaler.Suspend(acquisitionKey); suspErr != nil {
			e.build.Log().WithError(suspErr).Error("Failed to re-suspend acquisition after inner Prepare failed")
		}
		return &common.BuildError{
			Inner:         err,
			FailureReason: common.RunnerSystemFailure,
		}
	}

	// Then let inner executor restore its workload from its own fields.
	if se, ok := e.Executor.(common.SuspendableExecutor); ok {
		resumeCtx, resumeCancel := context.WithTimeout(ctx, 30*time.Second)
		defer resumeCancel()
		if err := se.Resume(resumeCtx, executorFields); err != nil {
			if suspErr := scaler.Suspend(acquisitionKey); suspErr != nil {
				e.build.Log().WithError(suspErr).Error("Failed to re-suspend acquisition after executor Resume failed")
			}
			return &common.BuildError{
				Inner:         fmt.Errorf("executor resume failed: %w", err),
				FailureReason: common.RunnerSystemFailure,
			}
		}
	}

	return nil
}

// parseEnvironmentKeyForResume parses the env key string and validates the
// runner-routing fields against the current runner config. Returns the
// acquisition key the autoscaler should resume and the executor-owned fields
// to forward to the inner SuspendableExecutor.Resume.
func parseEnvironmentKeyForResume(config *common.RunnerConfig, envKeyStr string) (string, url.Values, error) {
	key, err := common.ParseEnvironmentKey(envKeyStr)
	if err != nil {
		return "", nil, fmt.Errorf("parsing environment key: %w", err)
	}

	data, executorFields, err := parseAutoscalerEnvironmentKeyFields(key.Fields)
	if err != nil {
		return "", nil, err
	}

	if key.RunnerID != config.ID {
		return "", nil, fmt.Errorf("environment key was not issued by this runner")
	}
	if key.SystemID != config.GetSystemID() {
		return "", nil, fmt.Errorf("environment key was not issued by this machine")
	}

	return data.acquisitionKey, executorFields, nil
}

// taskscalerForResume returns the runner's taskscaler, validating it exists
// and supports the suspend/resume capability.
func (e *executor) taskscalerForResume(config *common.RunnerConfig) (taskscaler.Taskscaler, error) {
	scaler := e.provider.getRunnerTaskscaler(config)
	if scaler == nil {
		return nil, fmt.Errorf("taskscaler not initialized: cannot resume")
	}
	if !scaler.HasCapability(fleetingprovider.CapabilitySuspendResume) {
		return nil, fmt.Errorf("resume requested but the underlying provider does not support suspend/resume")
	}
	return scaler, nil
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

	if _, ok := e.Executor.(common.SuspendableExecutor); !ok {
		return fmt.Errorf("job requests suspension but the inner executor does not support it")
	}

	scaler := e.provider.getRunnerTaskscaler(options.Config)
	if scaler == nil {
		return fmt.Errorf("taskscaler not initialized: cannot validate suspension capability")
	}
	if !scaler.HasCapability(fleetingprovider.CapabilitySuspendResume) {
		return fmt.Errorf("job requests suspension but the underlying provider does not support it")
	}

	return nil
}

func (e *executor) Finish(err error) {
	e.Executor.Finish(err)
}

func (e *executor) Suspend(ctx context.Context) (url.Values, error) {
	acqRef, ok := e.build.ExecutorData.(*acquisitionRef)
	if !ok {
		return nil, fmt.Errorf("no acquisition ref data")
	}

	fields := url.Values{}
	if se, ok := e.Executor.(common.SuspendableExecutor); ok {
		innerFields, err := se.Suspend(ctx)
		if err != nil {
			return nil, fmt.Errorf("inner executor suspend: %w", err)
		}
		fields = innerFields
	}

	scaler := e.provider.getRunnerTaskscaler(&e.config)
	if scaler == nil {
		return nil, fmt.Errorf("taskscaler not initialized")
	}

	if err := scaler.Suspend(acqRef.key); err != nil {
		scaler.Release(acqRef.key)
		return nil, fmt.Errorf("marking slot suspended: %w", err)
	}

	af := autoscalerEnvironmentKeyFields{acquisitionKey: acqRef.key}.toFields()
	for k, v := range af {
		fields[k] = v
	}
	return fields, nil
}

func (e *executor) Resume(ctx context.Context, fields url.Values) error {
	if se, ok := e.Executor.(common.SuspendableExecutor); ok {
		return se.Resume(ctx, fields)
	}
	return fmt.Errorf("inner executor does not support resume")
}

func (e *executor) Cleanup() {
	e.Executor.Cleanup()
}

// ShouldSkipStage implements common.StageSkipper. The autoscaler executor asks
// the build pipeline to skip BuildStageGetSources when resuming a suspended
// environment, because the working directory is preserved from the previous
// job and a fresh git checkout would discard untracked files. The presence of
// a non-empty environment key (already FF-gated by getEnvironmentKey) is the
// signal that this is a resume path; the pipeline runs unchanged otherwise.
func (e *executor) ShouldSkipStage(stage common.BuildStage) (bool, string) {
	if stage != common.BuildStageGetSources {
		return false, ""
	}
	if getEnvironmentKey(e.build) == "" {
		return false, ""
	}
	return true, "resuming suspended environment"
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
