package common

import (
	"context"
	"encoding/json"
	"sync"
	"time"
)

type StatefulExecutor interface {
	Restore(ctx context.Context) error
	Resume(cmd ExecutorCommand) error
	StateMetadata() any
	SetStateMetadata(any)
}

type JobRuntimeState struct {
	sync.RWMutex

	inner            jobRuntimeStateInner
	resumedFromStage BuildStage
	notifCh          chan struct{}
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
	// The first time a state is set it's pending. Anything else means going back, and we don't want that.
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

func (s *JobRuntimeState) GetHealthCheckAt() time.Time {
	s.RLock()
	defer s.RUnlock()
	return s.inner.HealthCheckAt.Time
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
