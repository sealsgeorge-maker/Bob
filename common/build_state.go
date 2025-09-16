package common

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/sirupsen/logrus"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
)

type BuildState struct {
	*Build

	Job      *Job
	JobStore JobStore
	Ctx      context.Context

	trace    JobTrace
	executor Executor
}

func NewBuildState(
	ctx context.Context, jobResponse *JobResponse,
	build *Build, trace JobTrace, executor Executor,
	provider ExecutorProvider, config *RunnerConfig,
) (*BuildState, context.CancelFunc, error) {
	logger := logrus.WithFields(logrus.Fields{
		"job_id":          jobResponse.ID,
		"runner":          config.ShortDescription(),
		"fault_tolerance": true,
		"operation":       "NewBuildState",
	})

	if !featureflags.IsOn(logrus.WithField("name", featureflags.UseFaultTolerance), os.Getenv(featureflags.UseFaultTolerance)) {
		logger.WithField("fault_tolerance_enabled", false).Debug("Fault tolerance is disabled, skipping BuildState creation")
		return nil, nil, nil
	}

	logger.WithField("fault_tolerance_enabled", true).Debug("Fault tolerance enabled, initializing BuildState")

	store, err := provider.GetStore(config)
	if err != nil {
		logger.WithError(err).WithField("component", "job_store").Error("Failed to get job store for fault tolerance")
		return nil, nil, err
	}

	job, err := store.Get(jobResponse.ID)
	if err != nil {
		logger.WithError(err).WithField("component", "job_store").Error("Failed to get job from store")
		return nil, nil, err
	}

	logger.WithFields(logrus.Fields{
		"job_state":       job.State.String(),
		"component":       "job_store",
		"fault_tolerance": true,
	}).Debug("Retrieved job from store")

	b := &BuildState{
		Build:    build,
		Job:      job,
		JobStore: store,

		trace:    trace,
		executor: executor,
	}

	logger.WithFields(logrus.Fields{
		"resumed_from_stage": job.State.GetResumedFromStage(),
		"fault_tolerance":    true,
		"is_resumed":         job.State.IsResumed(),
	}).Debug("Created BuildState instance")

	var cancel context.CancelFunc
	b.Ctx, cancel = context.WithTimeout(ctx, b.GetBuildContextTimeout())

	b.setupStageHooks()

	return b, cancel, nil
}

func (b *BuildState) setCurrentStage(stage BuildStage) {
	b.Job.State.SetStage(stage)
}

func (b *BuildState) currentStage() BuildStage {
	return b.Job.State.GetStage()
}

func (b *BuildState) setCurrentState(state BuildRuntimeState) {
	b.Job.State.SetBuildState(state)
}

func (b *BuildState) currentState() BuildRuntimeState {
	return b.Job.State.GetBuildState()
}

func (b *BuildState) setupStageHooks() {
	b.OnBuildStageStartFns.Push(func(stage BuildStage) error {
		if stage == BuildStagePrepare {
			if err := b.initializeJobExecutorState(b.executor); err != nil {
				return err
			}
		}

		logger := b.Build.Log().WithFields(logrus.Fields{
			"job_id":          b.Job.ID,
			"stage":           stage,
			"job_state":       b.Job.State.String(),
			"fault_tolerance": true,
			"operation":       "OnBuildStageStart",
		})

		if b.Job.State.IsResumed() {
			if b.Job.State.GetResumedFromStage() != stage {
				logger.WithField("skipping_stage", true).Debug("Skipping already completed stage during resume")
				return ErrSkipBuildStage
			} else {
				logger.WithField("resuming_stage", true).Info("Reached resume point, continuing execution from this stage and enabling trace")
			}
		}

		return nil
	})

	b.OnBuildStageEndFns.Push(func(stage BuildStage) error {
		b.Job.State.UnsetResumedFromStage()
		return nil
	})

	b.OnBuildStageRun.Push(func(stage BuildStage) error {
		b.trace.Enable()
		return nil
	})
}

func (b *BuildState) GetBuildContextTimeout() time.Duration {
	timeout := b.GetBuildTimeout()
	if b.Job.State.IsResumed() {
		timeout -= time.Since(b.Job.State.GetStartedAt())
	}

	return timeout
}

func (b *BuildState) initializeJobExecutorState(executor Executor) error {
	logger := b.Build.Log().WithFields(logrus.Fields{
		"job_id":          b.Job.ID,
		"operation":       "initializeJobExecutorState",
		"fault_tolerance": true,
	})

	logger.Debug("Initializing job executor state")

	var statefulExecutor StatefulExecutor
	var ok bool
	if statefulExecutor, ok = executor.(StatefulExecutor); !ok {
		logger.WithFields(logrus.Fields{
			"executor_type": fmt.Sprintf("%T", executor),
			"stateful":      false,
		}).Debug("Executor is not stateful, skipping state initialization")
		return nil
	}

	logger.WithFields(logrus.Fields{
		"executor_type": fmt.Sprintf("%T", executor),
		"stateful":      true,
	}).Debug("Executor is stateful, checking for existing state")

	executorState := b.Job.State.GetExecutorState()
	if executorState == nil {
		logger.WithField("state_source", "new").Debug("No existing executor state found, setting current state")
		b.Job.State.SetExecutorState(statefulExecutor.GetState())
		logger.WithField("state_initialization", "success").Debug("Successfully initialized executor state from current executor")
		return nil
	}

	logger.WithField("state_source", "restored").Debug("Existing executor state found, attempting to restore")
	if !statefulExecutor.SetState(executorState) {
		logger.WithField("state_restoration", "failed").Error("Failed to restore executor state from stored state")
		return errors.New("failed to restore executor state")
	}

	logger.WithField("state_restoration", "success").Info("Successfully restored executor state from stored state")
	return nil
}
