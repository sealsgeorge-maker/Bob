package common

import (
	"context"
	"time"

	"github.com/sirupsen/logrus"
)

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

func (s *DefaultJobManager) SupportsState() bool {
	return true
}

// RequestJob requests a job from the store or the network. This method call associates the runner with a job.
// The second return value will always be true if a job was restored from storage. Otherwise, if a job was
// requested from the network, the second return value will be passed through from the network.
func (s *DefaultJobManager) RequestJob(ctx context.Context, config RunnerConfig, sessionInfo *SessionInfo) (*JobResponse, bool) {
	logger := config.Log().WithField("operation", "RequestJob")

	logger.Debug("Checking job store for resumable jobs")
	job, err := s.store.Request()
	if err != nil {
		config.Log().WithError(err).Errorln("Failed to request job from store")
	}

	if job != nil {
		logger.WithFields(logrus.Fields{
			"job":           job.ID,
			"current_stage": job.State.GetStage(),
			"build_state":   job.State.GetBuildState(),
			"retry_count":   job.State.GetRetries(),
			"trace_offset":  job.State.GetSentTrace(),
		}).Info("Found resumable job in store, marking as resumed")

		updateJobStore(s.store, job, config, JobStoreUpdate{ev: JobStoreUpdateResume})
		return job.JobResponse, true
	}

	logger.Debug("No resumable jobs found in store, requesting from GitLab")
	jobResponse, healthy := s.nw.RequestJob(ctx, config, sessionInfo)
	if jobResponse == nil {
		return nil, healthy
	}

	updateJobStore(s.store, NewJob(jobResponse), config, JobStoreUpdate{ev: JobStoreUpdateResume})
	return jobResponse, healthy
}

func (s *DefaultJobManager) ProcessJob(config RunnerConfig, credentials *JobCredentials) (JobTrace, error) {
	trace, err := s.nw.ProcessJob(config, credentials)
	if err != nil {
		return nil, err
	}

	trace.SetPatchFunc(func(config RunnerConfig, jobCredentials *JobCredentials, content []byte, startOffset int, debugModeEnabled bool) PatchTraceResult {
		return s.PatchTrace(config, jobCredentials, content, startOffset, debugModeEnabled)
	})

	trace.SetUpdateJobFunc(func(config RunnerConfig, jobCredentials *JobCredentials, jobInfo UpdateJobInfo) UpdateJobResult {
		return s.UpdateJob(config, jobCredentials, jobInfo)
	})

	job, err := s.store.Get(credentials.ID)
	if err != nil {
		return nil, err
	}

	if job.State.IsResumed() {
		trace.Disable()
	}

	// Perform immediate health update
	updateJobStore(s.store, job, config, JobStoreUpdate{ev: JobStoreUpdateHealth})
	go updateJobHealth(s.store, job, config, config.Store.GetHealthInterval(), trace.Done())

	return trace, nil
}

// updateJobHealth is now a standalone function decoupled from the manager
func updateJobHealth(store JobStore, job *Job, config RunnerConfig, healthInterval time.Duration, done <-chan struct{}) {
	t := time.NewTicker(healthInterval)
	defer t.Stop()

	for {
		select {
		case <-t.C:
			updateJobStore(store, job, config, JobStoreUpdate{ev: JobStoreUpdateHealth})
		case <-done:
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
	logger := config.Log().WithFields(logrus.Fields{
		"job":           job.ID,
		"update_type":   update.ev,
		"current_stage": job.State.GetStage(),
		"build_state":   job.State.GetBuildState(),
	})

	logger.Debug("Processing job store update")

	if update.ev == JobStoreUpdateRemove {
		logger.Info("Removing job from store (job completed or failed)")
		if err := store.Remove(job); err != nil {
			logger.WithError(err).Errorln("Failed to remove job")
		}
		return
	}

	switch update.ev {
	case JobStoreUpdateHealth:
		logger.Debug("Updating job health check timestamp")
	case JobStoreUpdateTrace:
		logger.WithField("trace_offset", update.sentTrace).Debug("Updating sent trace offset for resume capability")
		job.State.SetSentTrace(update.sentTrace)
	case JobStoreUpdateResume:
		logger.WithFields(logrus.Fields{
			"resumed_from_stage": job.State.GetResumedFromStage(),
			"retry_count":        job.State.GetRetries(),
		}).Info("Marking job as resumed from previous run")
		job.State.Resume()
	}

	// consider each update as a health check too
	job.State.UpdateHealth()
	logger.WithField("last_health_check", job.State.GetHealthCheckAt()).Debug("Updated job health timestamp")

	if err := store.Update(job); err != nil {
		logger.WithError(err).Errorln("Failed to update job in store")
	} else {
		logger.Debug("Successfully persisted job state to store")
	}
}

// JobStateToEncoded is a generic interface for types that can be converted
// to an encoded representation for storage. This is typically used to transform
// complex runtime state into a simpler format that can be efficiently serialized.
//
// The encoded type T should be a simple struct with basic types that can be
// easily serialized (e.g., via gob encoding).
type JobStateToEncoded[T any] interface {
	// ToEncoded converts the current state to its encoded representation.
	// Returns nil if there is no state to encode.
	ToEncoded() (T, error)
}

// JobStateFromEncoded is a generic interface for types that can be restored
// from an encoded representation. This is the counterpart to JobStateToEncoded
// and is used to reconstruct runtime state from stored data.
//
// The encoded type T should match the type returned by the corresponding
// JobStateToEncoded implementation.
type JobStateFromEncoded[T any] interface {
	// FromEncoded creates a new instance from the encoded representation.
	// Returns nil if the encoded data is nil.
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
	logrus.WithFields(logrus.Fields{
		"job_id":             j.ID,
		"job_stage":          j.State.GetStage(),
		"build_state":        j.State.GetBuildState(),
		"retries":            j.State.GetRetries(),
		"sent_trace":         j.State.GetSentTrace(),
		"health_check_at":    j.State.GetHealthCheckAt(),
		"resumed_from_stage": j.State.GetResumedFromStage(),
		"is_resumed":         j.State.IsResumed(),
	}).Debug("Encoding job for persistence - full state")

	job := &EncodedJob{JobResponse: j.JobResponse}

	state, err := j.State.ToEncoded()
	if err != nil {
		logrus.WithError(err).Error("Failed to encode job state")
		return nil, err
	}
	job.State = state

	logrus.WithField("job_id", j.ID).Debug("Successfully encoded job")
	return job, nil
}

func (from *EncodedJob) FromEncoded() (*Job, error) {
	if from == nil || from.JobResponse == nil {
		return nil, nil
	}

	logrus.WithFields(logrus.Fields{
		"job_id": from.JobResponse.ID,
	}).Debug("Decoding job from persistence")

	job := NewJob(from.JobResponse)
	var err error
	job.State, err = from.State.FromEncoded()
	if err != nil {
		logrus.WithError(err).Error("Failed to decode job state")
		return nil, err
	}

	logrus.WithFields(logrus.Fields{
		"job_id":             job.ID,
		"job_stage":          job.State.GetStage(),
		"build_state":        job.State.GetBuildState(),
		"retries":            job.State.GetRetries(),
		"sent_trace":         job.State.GetSentTrace(),
		"health_check_at":    job.State.GetHealthCheckAt(),
		"resumed_from_stage": job.State.GetResumedFromStage(),
		"is_resumed":         job.State.IsResumed(),
	}).Debug("Successfully decoded job - full state")

	return job, err
}

func NewJob(response *JobResponse) *Job {
	return &Job{
		JobResponse: response,
		State:       NewJobRuntimeState(),
	}
}
