package common

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// JobTraceProviderFunc is required to facilitate creating a new instance of JobTrace.
// We need the interface to avoid circular dependencies and to allow for mocking.
type JobTraceProviderFunc func(jobManager NetworkJobManager, config RunnerConfig, jobCredentials *JobCredentials, startOffset int64) (JobTrace, error)

// jobStorage holds the concurrent hashmap for storing jobs per job ID
type jobStorage struct {
	jobs sync.Map // key: job ID, value: *Job
}

var globalJobStorage = &jobStorage{}

type StatefulJobManager interface {
	RequestJobState(ctx context.Context, jobResponse *JobResponse) (*Job, error)
}

type DefaultJobManager struct {
	nw            Network
	store         JobStore
	traceProvider JobTraceProviderFunc
}

func NewStatefulJobManager(nw Network, store JobStore, traceProvider JobTraceProviderFunc) *DefaultJobManager {
	return &DefaultJobManager{
		nw:            nw,
		store:         store,
		traceProvider: traceProvider,
	}
}

// RequestJob requests a job from the store or the network. This method call associates the runner with a job.
// The second return value will always be true if a job was restored from storage. Otherwise, if a job was
// requested from the network, the second return value will be passed through from the network.
func (s *DefaultJobManager) RequestJob(ctx context.Context, config RunnerConfig, sessionInfo *SessionInfo) (*JobResponse, bool) {
	job, err := s.store.Request()
	if err != nil {
		config.Log().WithError(err).Errorln("Failed to request job from store")
	}

	if job != nil {
		globalJobStorage.jobs.Store(job.ID, job)
		updateJobStore(s.store, job, config, JobStoreUpdate{ev: JobStoreUpdateResume})
		return job.JobResponse, true
	}

	jobResponse, healthy := s.nw.RequestJob(ctx, config, sessionInfo)
	if jobResponse == nil {
		return nil, healthy
	}

	job = NewJob(jobResponse)
	globalJobStorage.jobs.Store(job.ID, job)
	return job.JobResponse, healthy
}

func (s *DefaultJobManager) RequestJobState(ctx context.Context, jobResponse *JobResponse) (*Job, error) {
	job, ok := globalJobStorage.jobs.Load(jobResponse.ID)
	if !ok {
		return nil, fmt.Errorf("No job state for job %q", jobResponse.ID)
	}

	return job.(*Job), nil
}

func (s *DefaultJobManager) ProcessJob(config RunnerConfig, credentials *JobCredentials) (JobTrace, error) {
	jobInterface, ok := globalJobStorage.jobs.Load(credentials.ID)
	if !ok {
		return nil, fmt.Errorf("no job found for job ID %d", credentials.ID)
	}

	job := jobInterface.(*Job)

	trace, err := s.traceProvider(s, config, credentials, job.State.GetSentTrace())
	if err != nil {
		return nil, err
	}

	trace.Start()

	if job.State.IsResumed() {
		trace.Disable()
	}

	go updateJobHealth(s.store, config, credentials.ID, trace, DefaultStoreHealthInterval)

	return trace, nil
}

// updateJobHealth is now a standalone function decoupled from the manager
func updateJobHealth(store JobStore, config RunnerConfig, jobID int64, trace JobTrace, healthInterval time.Duration) {
	t := time.NewTicker(healthInterval)
	defer t.Stop()

	for {
		select {
		case <-t.C:
			jobInterface, ok := globalJobStorage.jobs.Load(jobID)
			if ok {
				job := jobInterface.(*Job)
				updateJobStore(store, job, config, JobStoreUpdate{ev: JobStoreUpdateHealth})
			}
		case <-trace.Done():
			// Cleanup: remove job from hashmap when trace is done
			globalJobStorage.jobs.Delete(jobID)
			return
		}
	}
}

func (s *DefaultJobManager) UpdateJob(config RunnerConfig, jobCredentials *JobCredentials, jobInfo UpdateJobInfo) UpdateJobResult {
	jobInterface, ok := globalJobStorage.jobs.Load(jobCredentials.ID)
	if !ok {
		return UpdateJobResult{State: UpdateFailed}
	}
	job := jobInterface.(*Job)

	if jobInfo.State == Failed || jobInfo.State == Success {
		updateJobStore(s.store, job, config, JobStoreUpdate{ev: JobStoreUpdateRemove})
		// Cleanup: remove job from hashmap when job is finished
		globalJobStorage.jobs.Delete(jobCredentials.ID)
	}

	return s.nw.UpdateJob(config, jobCredentials, jobInfo)
}

func (s *DefaultJobManager) PatchTrace(config RunnerConfig, jobCredentials *JobCredentials, content []byte, startOffset int, debugModeEnabled bool) PatchTraceResult {
	jobInterface, ok := globalJobStorage.jobs.Load(jobCredentials.ID)
	if !ok {
		return PatchTraceResult{State: PatchFailed}
	}
	job := jobInterface.(*Job)

	patchResult := s.nw.PatchTrace(config, jobCredentials, content, startOffset, debugModeEnabled)
	if patchResult.State == PatchSucceeded || patchResult.State == PatchRangeMismatch {
		updateJobStore(s.store, job, config, JobStoreUpdate{ev: JobStoreUpdateTrace, sentTrace: int64(patchResult.SentOffset)})
	} else {
		updateJobStore(s.store, job, config, JobStoreUpdate{ev: JobStoreUpdateHealth})
	}

	return patchResult
}

// updateJobStore is now a standalone function that operates on the provided job and runner config
func updateJobStore(store JobStore, job *Job, config RunnerConfig, update JobStoreUpdate) {
	logger := config.Log().WithField("job", job.ID)
	logger.WithField("update", update).Debugln("Processing job event")

	if update.ev == JobStoreUpdateRemove {
		if err := store.Remove(job); err != nil {
			logger.WithError(err).Errorln("Failed to remove job")
		}
		return
	}

	switch update.ev {
	case JobStoreUpdateHealth:
	case JobStoreUpdateTrace:
		job.State.SetSentTrace(update.sentTrace)
	case JobStoreUpdateResume:
		job.State.Resume()
	}

	// consider each update as a health check too
	job.State.UpdateHealth()

	if err := store.Update(job); err != nil {
		logger.WithError(err).Errorln("Failed to update job")
	}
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
