package common

import (
	"errors"
	"sync"
	"time"
)

type jobStageStorage struct {
	job *Job
}

func (s *jobStageStorage) Store(stage BuildStage) {
	s.job.State.SetStage(stage)
}

func (s *jobStageStorage) Load() BuildStage {
	return s.job.State.GetStage()
}

type jobStateStorage struct {
	job *Job
}

func (s *jobStateStorage) Store(state BuildRuntimeState) {
	s.job.State.SetBuildState(state)
}

func (s *jobStateStorage) Load() BuildRuntimeState {
	return s.job.State.GetBuildState()
}

type FaultTolerantBuild struct {
	*Build

	jobLock sync.Mutex
	Job     *Job

	JobStore JobStore
}

func NewFaultTolerantBuild(job *Job, build *Build) *FaultTolerantBuild {
	ftb := &FaultTolerantBuild{
		Build:    build,
		Job:      job,
		JobStore: nil,
	}

	ftb.setupStageHooks()
	ftb.setupStageStorageHooks()

	return ftb
}

func (b *FaultTolerantBuild) setupStageStorageHooks() {
	b.Build.currentStage = &jobStageStorage{job: b.Job}
	b.Build.currentState = &jobStateStorage{job: b.Job}
}

func (b *FaultTolerantBuild) setupStageHooks() {
	b.OnBuildStageStartFns.Push(func(stage BuildStage) error {
		job := b.GetJob()
		if job.State.GetResumedFromStage() != "" && job.State.GetResumedFromStage() != stage {
			return skipStageError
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
		b.GetJob().State.UnsetResumedFromStage()
		return nil
	})
}

func (b *FaultTolerantBuild) setCurrentStage(stage BuildStage) {
	b.GetJob().State.SetStage(stage)
}

func (b *FaultTolerantBuild) CurrentStage() BuildStage {
	return b.GetJob().State.GetStage()
}

func (b *FaultTolerantBuild) setCurrentState(state BuildRuntimeState) {
	b.GetJob().State.SetBuildState(state)
}

func (b *FaultTolerantBuild) setCurrentStateIf(existingState BuildRuntimeState, newState BuildRuntimeState) {
	if b.CurrentState() != existingState {
		return
	}

	b.setCurrentState(newState)
}

func (b *FaultTolerantBuild) CurrentState() BuildRuntimeState {
	return b.GetJob().State.GetBuildState()
}

// GetJob is a getter that will return a proper Job object.
// It's mostly useful in tests where only the JobResponse is initialized
func (b *FaultTolerantBuild) GetJob() *Job {
	b.jobLock.Lock()
	defer b.jobLock.Unlock()

	if b.Job == nil {
		b.Job = NewJob(&b.JobResponse)
	}

	return b.Job
}

func (b *FaultTolerantBuild) GetBuildContextTimeout() time.Duration {
	timeout := b.GetBuildTimeout()
	if b.GetJob().State.IsResumed() {
		timeout -= time.Since(b.GetJob().State.GetStartedAt())
	}

	return timeout
}

func (b *FaultTolerantBuild) initializeJobExecutorState(executor Executor) error {
	var statefulExecutor StatefulExecutor
	var ok bool
	if statefulExecutor, ok = executor.(StatefulExecutor); !ok {
		return nil
	}

	executorState := b.GetJob().State.GetExecutorState()
	if executorState == nil {
		b.GetJob().State.SetExecutorState(statefulExecutor.GetState())
		return nil
	}

	if !statefulExecutor.SetState(executorState) {
		return errors.New("failed to restore executor state")
	}

	return nil
}

func (b *FaultTolerantBuild) enableTraceWhenResumed(stage BuildStage, trace JobTrace) {
	if b.GetJob().State.GetResumedFromStage() == stage {
		trace.Enable()
	}
}
