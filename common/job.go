package common

import (
	"context"
	"fmt"
	"time"
)

type StatefulJobManager interface {
	RequestJobState(jobID int64) (*Job, error)
}

type DefaultJobManager struct {
	store JobStore
	nw    NetworkJobManager
}

func NewDefaultJobManager(nw NetworkJobManager, store JobStore) *DefaultJobManager {
	return &DefaultJobManager{
		nw:    nw,
		store: store,
	}
}

func (s *DefaultJobManager) SupportsLocal() bool {
	return true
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
		updateJobStore(s.store, job, config, JobStoreUpdate{ev: JobStoreUpdateResume})
		return job.JobResponse, true
	}

	jobResponse, healthy := s.nw.RequestJob(ctx, config, sessionInfo)
	if jobResponse == nil {
		return nil, healthy
	}

	job = NewJob(jobResponse)
	return job.JobResponse, healthy
}

func (s *DefaultJobManager) RequestJobState(jobID int64) (*Job, error) {
	job, err := s.store.Get(jobID)
	if err != nil {
		return nil, err
	}
	if job == nil {
		return nil, fmt.Errorf("No job state for job %q", jobID)
	}
	return job, nil
}

func (s *DefaultJobManager) ProcessJob(config RunnerConfig, credentials *JobCredentials) (JobTrace, error) {
	trace, err := s.nw.ProcessJob(config, credentials)
	if err != nil {
		return nil, err
	}

	job, err := s.RequestJobState(credentials.ID)
	if err != nil {
		return nil, err
	}

	if job.State.IsResumed() {
		trace.Disable()
	}

	// Perform immediate health update
	updateJobStore(s.store, job, config, JobStoreUpdate{ev: JobStoreUpdateHealth})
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
			job, err := store.Get(jobID)
			if err == nil && job != nil {
				updateJobStore(store, job, config, JobStoreUpdate{ev: JobStoreUpdateHealth})
			}
		case <-trace.Done():
			return
		}
	}
}

func (s *DefaultJobManager) UpdateJob(config RunnerConfig, jobCredentials *JobCredentials, jobInfo UpdateJobInfo) UpdateJobResult {
	job, err := s.store.Get(jobCredentials.ID)
	if err != nil || job == nil {
		return UpdateJobResult{State: UpdateFailed}
	}

	if jobInfo.State == Failed || jobInfo.State == Success {
		updateJobStore(s.store, job, config, JobStoreUpdate{ev: JobStoreUpdateRemove})
	}

	return s.nw.UpdateJob(config, jobCredentials, jobInfo)
}

func (s *DefaultJobManager) PatchTrace(config RunnerConfig, jobCredentials *JobCredentials, content []byte, startOffset int, debugModeEnabled bool) PatchTraceResult {
	job, err := s.store.Get(jobCredentials.ID)
	if err != nil || job == nil {
		return PatchTraceResult{State: PatchFailed}
	}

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

type JobStateToEncoded[T any] interface {
	ToEncoded() (T, error)
}

type JobStateFromEncoded[T any] interface {
	FromEncoded() (T, error)
}

type Job struct {
	*JobResponse
	State *JobRuntimeState
}

type EncodedJob struct {
	*JobResponse
	State *EncodedJobRuntimeState
}

var _ JobStateToEncoded[*EncodedJob] = (*Job)(nil)

func (j *Job) ToEncoded() (*EncodedJob, error) {
	job := &EncodedJob{JobResponse: j.JobResponse}

	state, err := j.State.ToEncoded()
	if err != nil {
		return nil, err
	}
	job.State = state

	return job, nil
}

func (from *EncodedJob) FromEncoded() (*Job, error) {
	job := NewJob(from.JobResponse)
	var err error
	job.State, err = from.State.FromEncoded()

	return job, err
}

func NewJob(response *JobResponse) *Job {
	return &Job{
		JobResponse: response,
		State:       NewJobRuntimeState(),
	}
}
