package common

import (
	"context"
)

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
	job, err := s.store.RequestJob()
	if err != nil {
		// TODO:
		return nil, false
	}

	if job != nil {
		// TODO:
		job.State.Resume()
		s.job = job
		return s.job, true
	}

	jobResponse, healthy := s.nw.RequestJob(ctx, config, sessionInfo)
	s.job = NewJob(jobResponse)

	return s.job, healthy
}

func (s *StatefulJobManager) ProcessJob(config RunnerConfig, buildCredentials *JobCredentials, startOffset int64) (JobTrace, error) {
	trace, err := s.traceProvider.New(s, config, buildCredentials, startOffset)
	if err != nil {
		return nil, err
	}

	trace.Start()
	return trace, nil
}

func (s *StatefulJobManager) UpdateJob(config RunnerConfig, jobCredentials *JobCredentials, jobInfo UpdateJobInfo) UpdateJobResult {
	// Updates job state

	// Job states translate directly to build states
	s.job.State.SetBuildState(BuildRuntimeState(jobInfo.State))

	return s.nw.UpdateJob(config, jobCredentials, jobInfo)
}

func (s *StatefulJobManager) PatchTrace(config RunnerConfig, jobCredentials *JobCredentials, content []byte, startOffset int, debugModeEnabled bool) PatchTraceResult {
	patchResult := s.PatchTrace(config, jobCredentials, content, startOffset, debugModeEnabled)
	if patchResult.State == PatchSucceeded || patchResult.State == PatchRangeMismatch {
		s.job.State.SetSentTrace(int64(patchResult.SentOffset))
	}

	s.job.State.UpdateHealth()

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
