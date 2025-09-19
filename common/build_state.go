package common

import (
	"context"
	"errors"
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
	provider ExecutorProvider
}

func NewBuildState(
	ctx context.Context, jobResponse *JobResponse,
	build *Build, trace JobTrace, executor Executor,
	provider ExecutorProvider, config *RunnerConfig,
) (*BuildState, context.CancelFunc, error) {
	if !featureflags.IsOn(logrus.WithField("name", featureflags.UseFaultTolerance), os.Getenv(featureflags.UseFaultTolerance)) {
		return nil, nil, nil
	}

	store, err := provider.GetStore(config)
	if err != nil {
		return nil, nil, err
	}

	job, err := store.Get(jobResponse.ID)
	if err != nil {
		return nil, nil, err
	}
	if job == nil {
		job = NewJob(jobResponse)
	}

	b := &BuildState{
		Build:    build,
		Job:      job,
		JobStore: store,
	}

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
		if b.Job.State.GetResumedFromStage() != "" && b.Job.State.GetResumedFromStage() != stage {
			return ErrSkipBuildStage
		}

		return nil
	})

	b.OnBuildStageEndFns.Push(func(stage BuildStage) error {
		b.enableTraceWhenResumed(stage, b.trace)
		return nil
	})

	b.OnBuildStageEndFns.Push(func(stage BuildStage) error {
		if stage == BuildStagePrepareExecutor {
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
	var statefulExecutor StatefulExecutor
	var ok bool
	if statefulExecutor, ok = executor.(StatefulExecutor); !ok {
		return nil
	}

	executorState := b.Job.State.GetExecutorState()
	if executorState == nil {
		b.Job.State.SetExecutorState(statefulExecutor.GetState())
		return nil
	}

	if !statefulExecutor.SetState(executorState) {
		return errors.New("failed to restore executor state")
	}

	return nil
}

func (b *BuildState) enableTraceWhenResumed(stage BuildStage, trace JobTrace) {
	if b.Job.State.GetResumedFromStage() == stage {
		trace.Enable()
	}
}
