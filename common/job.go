package common

import (
	"context"
	"time"
)

type JobAPI[T any] interface {
	RequestJob(ctx context.Context, config RunnerConfig, sessionInfo *SessionInfo) (T, bool)
	UpdateJob(config RunnerConfig, jobCredentials *JobCredentials, jobInfo UpdateJobInfo) UpdateJobResult
	PatchTrace(config RunnerConfig, jobCredentials *JobCredentials, content []byte,
		startOffset int, debugModeEnabled bool) PatchTraceResult
}

type JobManager interface {
	JobAPI[*Job]

	ProcessJob(config RunnerConfig, buildCredentials *JobCredentials, startOffset int64) (JobTrace, error)
}

type JobTraceProvider interface {
	New(jobManager JobManager, config RunnerConfig, jobCredentials *JobCredentials, startOffset int64) (JobTrace, error)
}

type StatefulJobManager struct {
	nw            Network
	store         JobStore
	traceProvider JobTraceProvider

	job *Job
}

func NewStatefulJobManager(nw Network, store JobStore, traceProvider JobTraceProvider) *StatefulJobManager {
	return &StatefulJobManager{
		nw:            nw,
		store:         store,
		traceProvider: traceProvider,
	}
}

func (s *StatefulJobManager) RequestJob(ctx context.Context, config RunnerConfig, sessionInfo *SessionInfo) (*Job, bool) {
	job, err := s.store.Request()
	if err != nil {
		// TODO: log
		return nil, true
	}

	if job != nil {
		s.job = job
		return s.job, true
	}

	jobResponse, healthy := s.nw.RequestJob(ctx, config, sessionInfo)
	if jobResponse == nil {
		return nil, healthy
	}

	s.job = NewJob(jobResponse)
	return s.job, healthy
}

func (s *StatefulJobManager) ProcessJob(config RunnerConfig, buildCredentials *JobCredentials, startOffset int64) (JobTrace, error) {
	trace, err := s.traceProvider.New(s, config, buildCredentials, startOffset)
	if err != nil {
		return nil, err
	}

	trace.Start()

	go func() {
		// TODO: make timeout time in filter and this ticker interval configurable in the store
		// TODO: improve
		for {
			select {
			case <-time.After(10 * time.Second):
				s.updateJobStore(JobStoreUpdate{update: JobStoreUpdateHealth})
			case <-trace.Done():
				return
			}
		}
	}()

	go func() {
		<-trace.Done()
		if err := s.store.Remove(s.job.ID); err != nil {
			// TODO: log
		}
	}()

	return trace, nil
}

func (s *StatefulJobManager) updateJobStore(update JobStoreUpdate) {
	// TODO: should this be async and where?
	go func() {
		if err := s.store.Update(s.job, update); err != nil {
			// TODO: log
		}
	}()
}

func (s *StatefulJobManager) UpdateJob(config RunnerConfig, jobCredentials *JobCredentials, jobInfo UpdateJobInfo) UpdateJobResult {
	// Updates job state

	// Job states translate directly to build states
	// TODO: ?
	s.updateJobStore(JobStoreUpdate{
		update: JobStoreUpdateState,
		state:  BuildRuntimeState(jobInfo.State),
	})

	return s.nw.UpdateJob(config, jobCredentials, jobInfo)
}

func (s *StatefulJobManager) PatchTrace(config RunnerConfig, jobCredentials *JobCredentials, content []byte, startOffset int, debugModeEnabled bool) PatchTraceResult {
	patchResult := s.nw.PatchTrace(config, jobCredentials, content, startOffset, debugModeEnabled)
	if patchResult.State == PatchSucceeded || patchResult.State == PatchRangeMismatch {
		s.updateJobStore(JobStoreUpdate{update: JobStoreUpdateTrace, sentTrace: int64(patchResult.SentOffset)})
	} else {
		s.updateJobStore(JobStoreUpdate{update: JobStoreUpdateHealth})
	}

	return patchResult
}

type Job struct {
	*JobResponse
	State *JobRuntimeState
}

func NewJob(response *JobResponse) *Job {
	return &Job{
		JobResponse: response,
		State:       NewJobRuntimeState(),
	}
}
