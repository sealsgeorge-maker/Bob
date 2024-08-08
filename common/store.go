package common

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Store struct {
	job JobStore
}

func NewStore(jobStore JobStore) *Store {
	return &Store{
		job: jobStore,
	}
}

func (s *Store) Job() JobStore {
	return s.job
}

type jobRuntimeStateInner struct {
	Retries          int               `json:"retries"`
	BuildState       BuildRuntimeState `json:"state"`
	Stage            BuildStage        `json:"stage"`
	HealthCheckAt    TimeRFC3339       `json:"health_check_at"`
	StartedAt        TimeRFC3339       `json:"started_at"`
	SentTrace        int64             `json:"sent_trace"`
	ExecutorMetadata any               `json:"executor_metadata"`
}

type JobRuntimeState struct {
	sync.RWMutex

	inner            jobRuntimeStateInner
	resumedFromStage BuildStage
	notifCh          chan struct{}
}

func NewJobRuntimeState() *JobRuntimeState {
	return &JobRuntimeState{
		inner: jobRuntimeStateInner{
			Retries:       0,
			HealthCheckAt: NewTimeRFC3339(time.Now()),
			StartedAt:     NewTimeRFC3339(time.Now()),
		},

		notifCh: make(chan struct{}),
	}
}

func (s *JobRuntimeState) MarshalJSON() ([]byte, error) {
	return json.Marshal(s.inner)
}

func (s *JobRuntimeState) UnmarshalJSON(b []byte) error {
	*s = *NewJobRuntimeState()
	return json.Unmarshal(b, &s.inner)
}

func (s *JobRuntimeState) SetBuildState(state BuildRuntimeState) {
	s.Lock()
	defer s.Unlock()

	isSameState := s.inner.BuildState == state
	// If the state is already set at Running, Failed or anything else after Pending
	// we don't want to revert
	isStateAlreadySet := state == BuildRunStatePending && s.inner.BuildState != ""

	if isSameState || isStateAlreadySet {
		return
	}

	s.inner.BuildState = state
	s.NotifyChanged()
}

func (s *JobRuntimeState) GetBuildState() BuildRuntimeState {
	s.RLock()
	defer s.RUnlock()
	return s.inner.BuildState
}

func (s *JobRuntimeState) SetStage(stage BuildStage) {
	s.Lock()
	defer s.Unlock()

	if s.inner.Stage != stage {
		s.inner.Stage = stage
		s.NotifyChanged()
	}
}

func (s *JobRuntimeState) GetStage() BuildStage {
	s.RLock()
	defer s.RUnlock()
	return s.inner.Stage
}

func (s *JobRuntimeState) UpdateHealth() {
	s.Lock()
	defer s.Unlock()

	s.inner.HealthCheckAt = NewTimeRFC3339(time.Now())
	s.NotifyChanged()
}

func (s *JobRuntimeState) IsResumed() bool {
	s.RLock()
	defer s.RUnlock()
	return s.inner.Retries > 0
}

func (s *JobRuntimeState) Resume() {
	stage := s.GetStage()

	s.Lock()
	defer s.Unlock()

	s.inner.Retries++
	s.resumedFromStage = stage
	s.NotifyChanged()
}

func (s *JobRuntimeState) SetSentTrace(offset int64) {
	s.Lock()
	defer s.Unlock()

	if s.inner.SentTrace != offset {
		s.inner.SentTrace = offset
		s.NotifyChanged()
	}

}

func (s *JobRuntimeState) GetSentTrace() int64 {
	s.RLock()
	defer s.RUnlock()
	return s.inner.SentTrace
}

func (s *JobRuntimeState) GetStartedAt() time.Time {
	s.RLock()
	defer s.RUnlock()
	return s.inner.StartedAt.Time
}

func (s *JobRuntimeState) SetExecutorMetadata(metadata any) {
	s.Lock()
	defer s.Unlock()

	s.inner.ExecutorMetadata = metadata
	s.NotifyChanged()
}

func (s *JobRuntimeState) GetExecutorMetadata() any {
	s.RLock()
	defer s.RUnlock()
	return s.inner.ExecutorMetadata
}

func (s *JobRuntimeState) NotifyChanged() {
	select {
	case s.notifCh <- struct{}{}:
	default:
	}
}

func (s *JobRuntimeState) OnChangeChan() <-chan struct{} {
	return s.notifCh
}

type JobStore interface {
	// TODO: on save update HealthCheck too
	SubscribeSave(job *Job)
	OnSaveErrChan() <-chan error
	Load(jobID int64) (*Job, error)
	Remove(jobID int64) error
	FindJobToResume() (*Job, error)
	Close() error
}

type NoopJobStore struct{}

func (n NoopJobStore) SubscribeSave(_ *Job) {
}

func (n NoopJobStore) OnSaveErrChan() <-chan error {
	// TODO: can this be nil?
	return nil
}

func (n NoopJobStore) Load(_ int64) (*Job, error) {
	return nil, nil
}

func (n NoopJobStore) Remove(_ int64) error {
	return nil
}

func (n NoopJobStore) FindJobToResume() (*Job, error) {
	return nil, nil
}

func (n NoopJobStore) Close() error {
	return nil
}

// TODO: DRY autosaving
type FileJobStore struct {
	context context.Context
	cancel  func()

	dir    string
	runner *RunnerConfig

	subscriptions map[<-chan struct{}]*Job
	onSaveErrChan chan error
}

func NewFileJobStore(dir string, runner *RunnerConfig) *FileJobStore {
	ctx, cancel := context.WithCancel(context.Background())

	return &FileJobStore{
		context:       ctx,
		cancel:        cancel,
		dir:           dir,
		runner:        runner,
		subscriptions: make(map[<-chan struct{}]*Job),
	}
}

func (f *FileJobStore) FindJobToResume() (*Job, error) {
	files, err := os.ReadDir(f.dir)
	if err != nil {
		return nil, err
	}

	for _, file := range files {
		if !strings.HasSuffix(file.Name(), fmt.Sprintf("runner.%s-%s.json", f.runner.Name, f.runner.ShortDescription())) {
			continue
		}

		job, err := f.loadJobToResume(file.Name())
		if err != nil {
			return nil, err
		}

		if job != nil {
			return job, nil
		}
	}

	return nil, nil
}

func (f *FileJobStore) loadJobToResume(filename string) (*Job, error) {
	path := filepath.Join(f.dir, filename)
	job, err := f.load(path)
	if err != nil {
		removeErr := f.removeFile(path)
		if removeErr != nil {
			return nil, errors.Join(err, removeErr)
		}

		return nil, err
	}

	if job.State.GetBuildState() != BuildRunStatePending && job.State.GetBuildState() != BuildRunRuntimeRunning {
		// TODO: handle this better
		if err := f.Remove(job.ID); err != nil {
			return nil, err
		}
	}

	if time.Since(job.State.inner.HealthCheckAt.Time) > 30*time.Second {
		job.State.UpdateHealth()
		return job, nil
	}

	return nil, nil
}

func (f *FileJobStore) statePath(jobID int64) string {
	return filepath.Join(f.dir, fmt.Sprintf("state.job.%d.runner.%s-%s.json", jobID, f.runner.Name, f.runner.ShortDescription()))
}

func (f *FileJobStore) SubscribeSave(job *Job) {
	go func() {
		for {
			select {
			case <-f.context.Done():
				return
			case <-job.State.OnChangeChan():
				if err := f.save(job); err != nil {
					select {
					case f.onSaveErrChan <- err:
					default:
					}

				}
			}
		}

	}()
}

func (f *FileJobStore) save(job *Job) error {
	file := f.statePath(job.ID)
	b, err := json.Marshal(job)
	if err != nil {
		return err
	}

	return os.WriteFile(file, b, 0700)
}

func (f *FileJobStore) load(file string) (*Job, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}

	var job *Job
	if err := json.Unmarshal(b, &job); err != nil {
		return nil, err
	}

	return job, nil
}

func (f *FileJobStore) Load(jobID int64) (*Job, error) {
	return f.load(f.statePath(jobID))
}

func (f *FileJobStore) removeFile(filename string) error {
	if err := os.Remove(filename); err != nil {
		return fmt.Errorf("failed to remove job file: %w", err)
	}

	return nil
}

func (f *FileJobStore) Remove(jobID int64) error {
	return f.removeFile(f.statePath(jobID))
}

func (f *FileJobStore) OnSaveErrChan() <-chan error {
	return f.onSaveErrChan
}

func (f *FileJobStore) Close() error {
	f.cancel()

	// TODO: maybe?
	for _, job := range f.subscriptions {
		if err := f.save(job); err != nil {
			return err
		}
	}

	return nil
}
