package common

import (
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

type JobRuntimeState struct {
	sync.RWMutex

	Job              *JobResponse      `json:"job"`
	ResumedCount     int               `json:"retries"`
	state            BuildRuntimeState `json:"state"`
	stage            BuildStage        `json:"stage"`
	HealthCheckAt    TimeRFC3339       `json:"health_check_at"`
	StartedAt        TimeRFC3339       `json:"started_at"`
	SentTrace        int64             `json:"sent_trace"`
	ExecutorMetadata any               `json:"executor_metadata"`

	ResumedFromStage BuildStage

	// TODO: add flag if the state is updated so it can be used when saving to find noops
}

func NewJobRuntimeState() *JobRuntimeState {
	return &JobRuntimeState{
		ResumedCount:  0,
		HealthCheckAt: NewTimeRFC3339(time.Now()),
		StartedAt:     NewTimeRFC3339(time.Now()),
	}
}

func (s *JobRuntimeState) SetState(state BuildRuntimeState) {
	s.Lock()
	defer s.Unlock()
	s.state = state
}

func (s *JobRuntimeState) State() BuildRuntimeState {
	s.RLock()
	defer s.RUnlock()
	return s.state
}

func (s *JobRuntimeState) SetStage(stage BuildStage) {
	s.Lock()
	defer s.Unlock()
	s.stage = stage
}

func (s *JobRuntimeState) Stage() BuildStage {
	s.RLock()
	defer s.RUnlock()
	return s.stage
}

func (s *JobRuntimeState) UpdateHealth() {
	s.Lock()
	defer s.Unlock()
	s.HealthCheckAt = NewTimeRFC3339(time.Now())
}

func (s *JobRuntimeState) IsResumed() bool {
	s.RLock()
	defer s.RUnlock()
	return s.ResumedCount > 0
}

func (s *JobRuntimeState) Resume() {
	s.Lock()
	defer s.Unlock()
	s.ResumedCount++
	s.ResumedFromStage = s.Stage()
}

func (s *JobRuntimeState) CaughtUp() {
	s.Lock()
	defer s.Unlock()
	s.ResumedCount = 0
}

type StoreFilter func(job *Job) bool

var findRunningFilter = func(jrs *JobRuntimeState) bool {
	return time.Since(jrs.HealthCheckAt.Time) > 30*time.Second &&
		(jrs.State() == BuildRunStatePending || jrs.State() == BuildRunRuntimeRunning)
}

type JobStore interface {
	// TODO: on save update HealthCheck too
	Save(job *Job) error
	Load(jobID int64) (*Job, error)
	Remove(jobID int64) error
	FindJobToResume() (*Job, error)
}

type NoopJobStore struct{}

func (n NoopJobStore) Save(_ *Job) error {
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

// implement JobStore interface

//type FileJobStore struct {
//	dir    string
//	runner *RunnerConfig
//}
//
//func NewFileJobStore(dir string, runner *RunnerConfig) *FileJobStore {
//	return &FileJobStore{dir, runner}
//}
//
//func (f *FileJobStore) FindJobToResume() (*JobExecutionState, error) {
//	files, err := ioutil.ReadDir(f.dir)
//	if err != nil {
//		return nil, err
//	}
//
//	for _, file := range files {
//		if !strings.HasSuffix(file.Name(), fmt.Sprintf("runner.%s-%s.json", f.runner.Name, f.runner.ShortDescription())) {
//			continue
//		}
//
//		state, err := func() (*JobExecutionState, error) {
//			path := filepath.Join(f.dir, file.Name())
//			lock := flock.New(path)
//			if err := lock.Lock(); err != nil {
//				return nil, err
//			}
//			defer lock.Unlock()
//
//			state, err := f.load(path)
//			if err != nil {
//				return nil, err
//			}
//
//			if findRunningFilter(state) {
//				state.UpdateHealth()
//				if err := f.saveNoLocK(state); err != nil {
//					return nil, err
//				}
//
//				return state, nil
//			}
//
//			return nil, nil
//		}()
//
//		if err != nil {
//			return nil, err
//		}
//
//		if state != nil {
//			return state, nil
//		}
//	}
//
//	return nil, nil
//}
//
//func (f *FileJobStore) statePath(jobID int64) string {
//	return filepath.Join(f.dir, fmt.Sprintf("state.job.%d.runner.%s-%s.json", jobID, f.runner.Name, f.runner.ShortDescription()))
//}
//
//func (f *FileJobStore) saveNoLocK(state *JobExecutionState) error {
//	file := f.statePath(state.job.ID)
//	b, err := json.Marshal(state)
//	if err != nil {
//		return err
//	}
//
//	return ioutil.WriteFile(file, b, 0700)
//}
//
//func (f *FileJobStore) Save(state *JobExecutionState) error {
//	file := f.statePath(state.job.ID)
//	lock := flock.New(file)
//	if err := lock.Lock(); err != nil {
//		return err
//	}
//	defer lock.Unlock()
//
//	return f.saveNoLocK(state)
//}
//
//func (f *FileJobStore) load(file string) (*JobExecutionState, error) {
//	b, err := ioutil.ReadFile(file)
//	if err != nil {
//		return nil, err
//	}
//
//	var state *JobExecutionState
//	if err := json.Unmarshal(b, &state); err != nil {
//		return nil, err
//	}
//
//	return state, nil
//}
//
//func (f *FileJobStore) Load(jobID int64) (*JobExecutionState, error) {
//	return f.load(f.statePath(jobID))
//}
//
//func (f *FileJobStore) Remove(jobID int64) error {
//	file := f.statePath(jobID)
//	lock := flock.New(file)
//	if err := lock.Lock(); err != nil {
//		return err
//	}
//	defer lock.Unlock()
//
//	return os.Remove(file)
//}
