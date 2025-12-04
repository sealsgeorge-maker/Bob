package common

import (
	"context"
	"time"

	"github.com/pkg/errors"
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

// RequestJob requests a job from the store or the network. This method call associates the runner with a job.
// The second return value will always be true if a job was restored from storage. Otherwise, if a job was
// requested from the network, the second return value will be passed through from the network.
func (s *DefaultJobManager) RequestJob(ctx context.Context, config RunnerConfig, sessionInfo *SessionInfo) (*JobResponse, bool) {
	logger := config.Log().WithFields(logrus.Fields{
		"operation":       "RequestJob",
		"fault_tolerance": true,
	})

	logger.WithField("component", "job_store").Debug("Checking job store for resumable jobs")
	job, err := s.store.Request()
	if err != nil {
		logger.WithError(err).WithField("component", "job_store").Errorln("Failed to request job from store")
	}

	if job != nil {
		logger.WithFields(logrus.Fields{
			"job_id":          job.ID,
			"job_state":       job.State.String(),
			"fault_tolerance": true,
			"is_resume":       true,
		}).Info("Found resumable job in store, marking as resumed")

		updateJobStore(s.store, job, config, JobStoreUpdate{ev: JobStoreUpdateResume})
		return job.JobResponse, true
	}

	logger.WithField("source", "gitlab").Debug("No resumable jobs found in store, requesting from GitLab")
	jobResponse, healthy := s.nw.RequestJob(ctx, config, sessionInfo)
	if jobResponse == nil {
		return nil, healthy
	}

	// Create new job entry in store (not a resume - this is a fresh job)
	logger.WithFields(logrus.Fields{
		"job_id":          jobResponse.ID,
		"fault_tolerance": true,
		"is_resume":       false,
	}).Info("Adding new job to store")
	updateJobStore(s.store, NewJob(jobResponse), config, JobStoreUpdate{ev: JobStoreUpdateHealth})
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

	if err := trace.SetOffset(job.State.GetSentTrace()); err != nil {
		return nil, errors.Wrap(err, "failed to set offset")
	}

	if job.State.IsResumed() {
		trace.Disable()
	}

	// Perform immediate health update
	updateJobStore(s.store, job, config, JobStoreUpdate{ev: JobStoreUpdateHealth})

	go updateJobHealth(s.store, job, config, config.Store.GetHealthInterval(), trace.Done())

	return trace, nil
}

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

	result := s.nw.UpdateJob(config, jobCredentials, jobInfo)
	if result.State == UpdateSucceeded && (jobInfo.State == Failed || jobInfo.State == Success) {
		updateJobStore(s.store, job, config, JobStoreUpdate{ev: JobStoreUpdateRemove})
	}

	return result
}

func (s *DefaultJobManager) PatchTrace(config RunnerConfig, jobCredentials *JobCredentials, content []byte, startOffset int, debugModeEnabled bool) PatchTraceResult {
	job, err := s.store.Get(jobCredentials.ID)
	if err != nil || job == nil {
		return PatchTraceResult{State: PatchFailed}
	}

	patchResult := s.nw.PatchTrace(config, jobCredentials, content, startOffset, debugModeEnabled)
	switch patchResult.State {
	case PatchSucceeded:
		// Only update stored sentTrace on successful patches, not on range mismatches
		updateJobStore(s.store, job, config, JobStoreUpdate{ev: JobStoreUpdateTrace, sentTrace: int64(patchResult.SentOffset)})

	case PatchRangeMismatch:
		// On range mismatch, don't update stored sentTrace - the offset represents GitLab's expectation, not confirmed delivery
		config.Log().WithFields(logrus.Fields{
			"job_id":           jobCredentials.ID,
			"attempted_offset": startOffset,
			"expected_offset":  patchResult.SentOffset,
			"fault_tolerance":  true,
		}).Debug("Range mismatch detected, not updating stored sentTrace until successful patch")
		updateJobStore(s.store, job, config, JobStoreUpdate{ev: JobStoreUpdateHealth})
	default:
		updateJobStore(s.store, job, config, JobStoreUpdate{ev: JobStoreUpdateHealth})
	}

	return patchResult
}

// updateJobStore is now a standalone function that operates on the provided job and runner config
func updateJobStore(store JobStore, job *Job, config RunnerConfig, update JobStoreUpdate) {
	logger := config.Log().WithFields(logrus.Fields{
		"job_id":          job.ID,
		"update_type":     update.ev,
		"fault_tolerance": true,
		"component":       "job_store",
	})

	logger.Debug("Processing job store update")

	if update.ev == JobStoreUpdateRemove {
		logger.WithFields(logrus.Fields{
			"job_state": job.State.String(),
			"operation": "remove_job",
		}).Info("Removing job from store (job completed or failed)")
		if err := store.Remove(job); err != nil {
			logger.WithError(err).WithField("operation", "remove_job").Errorln("Failed to remove job from store")
		}
		return
	}

	switch update.ev {
	case JobStoreUpdateHealth:
		logger.WithField("operation", "health_update").Debug("Updating job health check timestamp")
	case JobStoreUpdateTrace:
		previousTrace := job.State.GetSentTrace()
		traceDiff := update.sentTrace - previousTrace
		logger.WithFields(logrus.Fields{
			"previous_trace_offset": previousTrace,
			"new_trace_offset":      update.sentTrace,
			"trace_diff":            traceDiff,
			"operation":             "trace_update",
		}).Debug("Updating sent trace offset for resume capability")
		
		// Log significant trace jumps that might indicate lost data
		if previousTrace > 0 && traceDiff > 5000 {
			logger.WithFields(logrus.Fields{
				"previous_trace_offset": previousTrace,
				"new_trace_offset":      update.sentTrace,
				"trace_jump_size":       traceDiff,
			}).Warning("Large trace offset jump detected - potential log gap")
		}
		
		job.State.SetSentTrace(update.sentTrace)
	case JobStoreUpdateResume:
		logger.WithField("operation", "resume_job").Info("Marking job as resumed from previous run")
		job.State.Resume()
	}

	// consider each update as a health check too
	job.State.UpdateHealth()
	logger = logger.WithField("job_state", job.State.String())
	logger.WithFields(logrus.Fields{
		"last_health_check": job.State.GetHealthCheckAt(),
		"operation":         "health_check",
	}).Debug("Updated job health timestamp")

	if err := store.Update(job); err != nil {
		logger.WithError(err).WithField("operation", "store_update").Errorln("Failed to update job in store")
	} else {
		logger.WithField("operation", "store_update").Debug("Successfully persisted job state to store")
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
		"job_id":          j.ID,
		"job_state":       j.State.String(),
		"health_at":       j.State.GetHealthCheckAt().Format("15:04:05"),
		"started_at":      j.State.GetStartedAt().Format("15:04:05"),
		"fault_tolerance": true,
		"operation":       "encode_job",
	}).Debug("Encoding job for persistence")

	job := &EncodedJob{JobResponse: j.JobResponse}

	state, err := j.State.ToEncoded()
	if err != nil {
		logrus.WithFields(logrus.Fields{
			"job_id":          j.ID,
			"operation":       "encode_job",
			"fault_tolerance": true,
		}).WithError(err).Error("Failed to encode job state")
		return nil, err
	}
	job.State = state

	logrus.WithFields(logrus.Fields{
		"job_id":          j.ID,
		"fault_tolerance": true,
		"operation":       "encode_job",
	}).Debug("Successfully encoded job")
	return job, nil
}

func (from *EncodedJob) FromEncoded() (*Job, error) {
	if from == nil || from.JobResponse == nil {
		return nil, nil
	}

	logrus.WithFields(logrus.Fields{
		"job_id":          from.JobResponse.ID,
		"fault_tolerance": true,
		"operation":       "decode_job",
	}).Debug("Decoding job from persistence")

	job := NewJob(from.JobResponse)
	var err error
	job.State, err = from.State.FromEncoded()
	if err != nil {
		logrus.WithFields(logrus.Fields{
			"job_id":          from.JobResponse.ID,
			"operation":       "decode_job",
			"fault_tolerance": true,
		}).WithError(err).Error("Failed to decode job state")
		return nil, err
	}

	logrus.WithFields(logrus.Fields{
		"job_id":          job.ID,
		"job_state":       job.State.String(),
		"health_at":       job.State.GetHealthCheckAt().Format("15:04:05"),
		"started_at":      job.State.GetStartedAt().Format("15:04:05"),
		"fault_tolerance": true,
		"operation":       "decode_job",
	}).Debug("Successfully decoded job from persistence")

	return job, err
}

func NewJob(response *JobResponse) *Job {
	return &Job{
		JobResponse: response,
		State:       NewJobRuntimeState(),
	}
}
