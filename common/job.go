package common

import (
	"context"
	"fmt"
	"time"

	"github.com/sirupsen/logrus"
)

//go:generate mockery --name=JobManager --inpackage
type JobManager interface {
	UpdateJob(jobCredentials *JobCredentials, jobInfo UpdateJobInfo) UpdateJobResult
	PatchTrace(jobCredentials *JobCredentials, content []byte, startOffset int, debugModeEnabled bool) PatchTraceResult
	RequestJob(ctx context.Context, sessionInfo *SessionInfo) (*Job, bool)
	ProcessJob(buildCredentials *JobCredentials) (JobTrace, error)
}

//go:generate mockery --name=JobTraceProvider --inpackage
type JobTraceProvider interface {
	New(jobManager JobManager, config RunnerConfig, jobCredentials *JobCredentials, startOffset int64) (JobTrace, error)
}

type StatefulJobManager struct {
	nw            Network
	store         JobStore
	traceProvider JobTraceProvider
	config        *RunnerConfig
	logger        logrus.FieldLogger

	job *Job
}

func NewStatefulJobManager(nw Network, store JobStore, traceProvider JobTraceProvider, config *RunnerConfig) *StatefulJobManager {
	return &StatefulJobManager{
		nw:            nw,
		store:         store,
		traceProvider: traceProvider,
		config:        config,
		logger:        config.Log(),
	}
}

// RequestJob requests a job from the store or the network. This method call associates the manager with a job.
// It must be called first. Calling other methods before RequestJob will result in a panic.
func (s *StatefulJobManager) RequestJob(ctx context.Context, sessionInfo *SessionInfo) (*Job, bool) {
	job, err := s.store.Request()
	if err != nil {
		s.logger.WithError(err).Errorln("Failed to request job from store")
	}

	if job != nil {
		s.job = job
		s.updateJobStore(JobStoreUpdate{ev: JobStoreUpdateResume})
		return s.job, true
	}

	jobResponse, healthy := s.nw.RequestJob(ctx, *s.config, sessionInfo)
	if jobResponse == nil {
		return nil, healthy
	}

	s.job = NewJob(jobResponse)
	return s.job, healthy
}

func (s *StatefulJobManager) ProcessJob(credentials *JobCredentials) (JobTrace, error) {
	trace, err := s.traceProvider.New(s, *s.config, credentials, s.job.State.GetSentTrace())
	if err != nil {
		return nil, err
	}

	trace.Start()

	if s.job.State.IsResumed() {
		trace.Disable()
	}

	go s.updateJobHealth(s.config.Store.GetHealthInterval(), trace.Done())

	return trace, nil
}

func (s *StatefulJobManager) updateJobHealth(healthInterval time.Duration, done <-chan struct{}) {
	t := time.NewTicker(healthInterval)
	defer t.Stop()

	for {
		select {
		case <-t.C:
			s.updateJobStore(JobStoreUpdate{ev: JobStoreUpdateHealth})
		case <-done:
			return
		}
	}
}

func (s *StatefulJobManager) UpdateJob(jobCredentials *JobCredentials, jobInfo UpdateJobInfo) UpdateJobResult {
	if jobInfo.State == Failed || jobInfo.State == Success {
		s.updateJobStore(JobStoreUpdate{ev: JobStoreUpdateRemove})
	}

	return s.nw.UpdateJob(*s.config, jobCredentials, jobInfo)
}

func (s *StatefulJobManager) PatchTrace(jobCredentials *JobCredentials, content []byte, startOffset int, debugModeEnabled bool) PatchTraceResult {
	fmt.Printf("MARKER: PatchTrace %s\n", content)
	patchResult := s.nw.PatchTrace(*s.config, jobCredentials, content, startOffset, debugModeEnabled)
	fmt.Printf("MARKER: PatchTraceResult %v\n", patchResult)
	if patchResult.State == PatchSucceeded || patchResult.State == PatchRangeMismatch {
		s.updateJobStore(JobStoreUpdate{ev: JobStoreUpdateTrace, sentTrace: int64(patchResult.SentOffset)})
	} else {
		s.updateJobStore(JobStoreUpdate{ev: JobStoreUpdateHealth})
	}

	return patchResult
}

func (s *StatefulJobManager) updateJobStore(update JobStoreUpdate) {
	s.log().
		WithField("update", update).
		Debugln("Processing job event")

	if update.ev == JobStoreUpdateRemove {
		if err := s.store.Remove(s.job); err != nil {
			s.log().WithError(err).Errorln("Failed to remove job")
		}

		return
	}

	switch update.ev {
	case JobStoreUpdateHealth:
	case JobStoreUpdateTrace:
		s.job.State.SetSentTrace(update.sentTrace)
	case JobStoreUpdateResume:
		s.job.State.Resume()
	}

	// consider each update as a health check too
	s.job.State.UpdateHealth()

	fmt.Printf("MARKER: Update job store %v\n", update)
	if err := s.store.Update(s.job); err != nil {
		s.log().WithError(err).Errorln("Failed to update job")
	}
}

func (s *StatefulJobManager) log() logrus.FieldLogger {
	if s.job == nil {
		return s.logger
	}

	return s.logger.WithField("job", s.job.ID)
}

type JobMarshalInto[T any] interface {
	MarshalInto() (T, error)
}

type JobUnmarshalInto[T any] interface {
	UnmarshalInto() (T, error)
}

type Job struct {
	*JobResponse
	State *JobRuntimeState
}

var _ JobMarshalInto[*encodedJob] = &Job{}

type encodedJob struct {
	*JobResponse
	State *encodedJobRuntimeState
}

var _ JobUnmarshalInto[*Job] = &encodedJob{}

func (j *Job) MarshalInto() (*encodedJob, error) {
	job := &encodedJob{JobResponse: j.JobResponse}

	state, err := j.State.MarshalInto()
	if err != nil {
		return nil, err
	}
	job.State = state

	return job, nil
}

func (from *encodedJob) UnmarshalInto() (*Job, error) {
	job := NewJob(from.JobResponse)
	var err error
	job.State, err = from.State.UnmarshalInto()

	return job, err
}

func NewJob(response *JobResponse) *Job {
	return &Job{
		JobResponse: response,
		State:       NewJobRuntimeState(),
	}
}
