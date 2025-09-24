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
		"job":    jobResponse.ID,
		"runner": config.ShortDescription(),
	})

	if !featureflags.IsOn(logrus.WithField("name", featureflags.UseFaultTolerance), os.Getenv(featureflags.UseFaultTolerance)) {
		logger.Debug("Fault tolerance is disabled, skipping BuildState creation")
		return nil, nil, nil
	}

	logger.Debug("Fault tolerance enabled, initializing BuildState")

	store, err := provider.GetStore(config)
	if err != nil {
		logger.WithError(err).Error("Failed to get job store for fault tolerance")
		return nil, nil, err
	}

	job, err := store.Get(jobResponse.ID)
	if err != nil {
		logger.WithError(err).Error("Failed to get job from store")
		return nil, nil, err
	}

	logger.WithFields(logrus.Fields{
		"job_state":     job.State.GetBuildState(),
		"current_stage": job.State.GetStage(),
		"is_resumed":    job.State.IsResumed(),
	}).Debug("Retrieved job from store")

	b := &BuildState{
		Build:    build,
		Job:      job,
		JobStore: store,

		trace:    trace,
		executor: executor,
	}

	logger.WithField("resumed_from_stage", job.State.GetResumedFromStage()).Debug("Created BuildState instance")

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
		logger := b.Build.Log().WithFields(logrus.Fields{
			"stage":              stage,
			"resumed_from_stage": b.Job.State.GetResumedFromStage(),
			"is_resumed":         b.Job.State.IsResumed(),
		})

		if b.Job.State.GetResumedFromStage() != "" && b.Job.State.GetResumedFromStage() != stage {
			logger.Debug("Skipping already completed stage during resume")
			return ErrSkipBuildStage
		}

		if b.Job.State.GetResumedFromStage() == stage {
			logger.Debug("Reached resume point, continuing execution from this stage")
		}

		return nil
	})

	b.OnBuildStageEndFns.Push(func(stage BuildStage) error {
		b.Build.Log().WithField("stage", stage).Debug("Stage completed, enabling trace if at resume point")
		b.enableTraceWhenResumed(stage, b.trace)
		return nil
	})

	b.OnBuildStageEndFns.Push(func(stage BuildStage) error {
		if stage == BuildStagePrepare {
			b.initializeJobExecutorState(b.executor)
		}

		return nil
	})

	b.OnBuildStageEndFns.Push(func(stage BuildStage) error {
		b.Job.State.UnsetResumedFromStage()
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
		"method": "initializeJobExecutorState",
		"job_id": b.Job.ID,
	})

	logger.Debug("Initializing job executor state")

	var statefulExecutor StatefulExecutor
	var ok bool
	if statefulExecutor, ok = executor.(StatefulExecutor); !ok {
		logger.WithField("executor_type", fmt.Sprintf("%T", executor)).Debug("Executor is not stateful, skipping state initialization")
		return nil
	}

	logger.WithField("executor_type", fmt.Sprintf("%T", executor)).Debug("Executor is stateful, checking for existing state")

	executorState := b.Job.State.GetExecutorState()
	if executorState == nil {
		logger.Debug("No existing executor state found, setting current state")
		b.Job.State.SetExecutorState(statefulExecutor.GetState())
		logger.Debug("Successfully initialized executor state from current executor")
		return nil
	}

	logger.Debug("Existing executor state found, attempting to restore")
	if !statefulExecutor.SetState(executorState) {
		logger.Error("Failed to restore executor state from stored state")
		return errors.New("failed to restore executor state")
	}

	logger.Debug("Successfully restored executor state from stored state")
	return nil
}

func (b *BuildState) enableTraceWhenResumed(stage BuildStage, trace JobTrace) {
	if b.Job.State.GetResumedFromStage() == stage {
		trace.Enable()
	}
}
