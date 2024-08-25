package common

import (
	"context"
	"sync"
	"time"
)

type StatefulExecutor interface {
	Restore(ctx context.Context) error
	Resume(cmd ExecutorCommand) error
	GetState() any
	SetState(any) bool
}

// JobRuntimeState represents the state of a job that can be serialized to a store.
// All public fields must be accessed through their respective getters and setters.
type JobRuntimeState struct {
	mu sync.RWMutex

	resumedFromStage BuildStage

	Retries               int               `json:"retries"`
	BuildState            BuildRuntimeState `json:"state"`
	Stage                 BuildStage        `json:"stage"`
	JobState              JobState          `json:"job_state"`
	HealthCheckAt         TimeRFC3339       `json:"health_check_at"`
	StartedAt             TimeRFC3339       `json:"started_at"`
	SentTrace             int64             `json:"sent_trace"`
	ExecutorStateMetadata any               `json:"executor_metadata"`
}

func NewJobRuntimeState() *JobRuntimeState {
	now := NewTimeRFC3339(time.Now())

	return &JobRuntimeState{
		HealthCheckAt: now,
		StartedAt:     now,
	}
}

func (s *JobRuntimeState) SetBuildState(state BuildRuntimeState) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// The first time a state is set it's pending. Anything else means going back, and we don't want that.
	isStateAlreadySet := state == BuildRunStatePending && s.BuildState != ""

	if isStateAlreadySet {
		return
	}

	s.BuildState = state
}

func (s *JobRuntimeState) GetBuildState() BuildRuntimeState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.BuildState
}

func (s *JobRuntimeState) SetStage(stage BuildStage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Stage = stage
}

func (s *JobRuntimeState) GetStage() BuildStage {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.Stage
}

func (s *JobRuntimeState) UpdateHealth() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.HealthCheckAt = NewTimeRFC3339(time.Now())
}

func (s *JobRuntimeState) GetHealthCheckAt() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.HealthCheckAt.Time
}

func (s *JobRuntimeState) IsResumed() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.Retries > 0
}

func (s *JobRuntimeState) Resume() {
	stage := s.GetStage()

	s.mu.Lock()
	defer s.mu.Unlock()

	s.Retries++
	s.resumedFromStage = stage
}

func (s *JobRuntimeState) SetSentTrace(offset int64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.SentTrace = offset
}

func (s *JobRuntimeState) GetSentTrace() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.SentTrace
}

func (s *JobRuntimeState) GetStartedAt() time.Time {
	return s.StartedAt.Time
}

func (s *JobRuntimeState) SetExecutorState(state any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ExecutorStateMetadata = state
}

func (s *JobRuntimeState) GetExecutorState() any {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.ExecutorStateMetadata
}
