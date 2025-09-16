package common

import (
	"context"
	"encoding/gob"
	"fmt"
	"reflect"
	"sync"
	"time"

	"github.com/sirupsen/logrus"
)

// StatefulExecutor is an interface that executors can implement to support
// stateful job execution. This allows jobs to be resumed after interruption,
// preserving their execution state and progress.
//
// Executors implementing this interface can persist their internal state
// to a job store and restore it when resuming execution. This enables
// fault-tolerant job execution where jobs can survive runner restarts,
// network failures, or other interruptions.
type StatefulExecutor interface {
	// Resume restores the executor's state from a previous run and continues
	// execution from where it left off. This method is called instead of
	// Prepare() when resuming a stateful job.
	//
	// The executor should restore all necessary state (pods, services, credentials, etc.)
	// and continue monitoring the job's execution.
	//
	// Returns an error if the state cannot be restored or execution cannot continue.
	Resume(ctx context.Context) error

	// GetState returns the current internal state of the executor that should
	// be persisted. The returned state must be serializable (e.g., via gob encoding).
	//
	// This method is called periodically by the job manager to save the executor's
	// state. The state should include all information necessary to resume execution,
	// such as resource identifiers, progress markers, and configuration.
	//
	// Returns nil if there is no state to persist.
	GetState() any

	// SetState attempts to restore the executor's internal state from a previously
	// saved state. This method is called before Resume() to initialize the executor
	// with its previous state.
	//
	// The provided state will be of the same type as returned by GetState().
	// The executor should validate and apply the state, returning false if the
	// state is invalid or cannot be applied.
	//
	// Returns true if the state was successfully set, false otherwise.
	SetState(any) bool
}

// JobRuntimeState represents the state of a job that can be serialized to a store.
type JobRuntimeState struct {
	mu sync.RWMutex

	resumedFromStage BuildStage

	retries               int
	buildState            BuildRuntimeState
	stage                 BuildStage
	healthCheckAt         time.Time
	startedAt             time.Time
	sentTrace             int64
	executorStateMetadata any
}

var _ JobStateToEncoded[*EncodedJobRuntimeState] = (*JobRuntimeState)(nil)

type EncodedJobRuntimeState struct {
	Retries               int
	BuildState            BuildRuntimeState
	Stage                 BuildStage
	HealthCheckAt         time.Time
	StartedAt             time.Time
	SentTrace             int64
	ExecutorStateMetadata any
}

var _ JobStateFromEncoded[*JobRuntimeState] = (*EncodedJobRuntimeState)(nil)

var registeredJobStates sync.Map

func RegisterJobState(state any) {
	_, loaded := registeredJobStates.LoadOrStore(reflect.TypeOf(state), nil)
	if loaded {
		return
	}

	// Register the state type, so it can be encoded/decoded
	// by the gob package. Since we currently only support gob
	// this function abstracts gob away from executors.
	gob.Register(state)
}

func init() {
	RegisterJobState(&EncodedJobRuntimeState{})
}

func (s *JobRuntimeState) ToEncoded() (*EncodedJobRuntimeState, error) {
	if s == nil {
		return nil, nil
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	logrus.WithFields(logrus.Fields{
		"state":              s.String(),
		"has_executor_state": s.executorStateMetadata != nil,
		"health_at":          s.healthCheckAt.Format("15:04:05"),
		"started_at":         s.startedAt.Format("15:04:05"),
	}).Debug("Encoding job runtime state for persistence")

	executorStateMetadata := s.executorStateMetadata
	if state, ok := executorStateMetadata.(JobStateToEncoded[any]); ok {
		logrus.Debug("Encoding executor-specific state metadata")
		var err error
		executorStateMetadata, err = state.ToEncoded()
		if err != nil {
			logrus.WithError(err).Error("Failed to encode executor state metadata")
			return nil, err
		}
	}

	logrus.Debug("Successfully encoded job runtime state")
	return &EncodedJobRuntimeState{
		Retries:               s.retries,
		BuildState:            s.buildState,
		Stage:                 s.stage,
		HealthCheckAt:         s.healthCheckAt,
		StartedAt:             s.startedAt,
		SentTrace:             s.sentTrace,
		ExecutorStateMetadata: executorStateMetadata,
	}, nil
}

func (from *EncodedJobRuntimeState) FromEncoded() (*JobRuntimeState, error) {
	if from == nil {
		return nil, nil
	}

	logrus.WithFields(logrus.Fields{
		"stage":              from.Stage,
		"build_state":        from.BuildState,
		"retries":            from.Retries,
		"sent_trace":         from.SentTrace,
		"health_check_at":    from.HealthCheckAt,
		"started_at":         from.StartedAt,
		"has_executor_state": from.ExecutorStateMetadata != nil,
	}).Debug("Decoding job runtime state from persistence - full state")

	executorStateMetadata := from.ExecutorStateMetadata
	if state, ok := executorStateMetadata.(JobStateFromEncoded[any]); ok {
		logrus.Debug("Decoding executor-specific state metadata")
		var err error
		executorStateMetadata, err = state.FromEncoded()
		if err != nil {
			logrus.WithError(err).Error("Failed to decode executor state metadata")
			return nil, err
		}
	}

	logrus.Debug("Successfully decoded job runtime state")
	return &JobRuntimeState{
		retries:               from.Retries,
		buildState:            from.BuildState,
		stage:                 from.Stage,
		healthCheckAt:         from.HealthCheckAt,
		startedAt:             from.StartedAt,
		sentTrace:             from.SentTrace,
		executorStateMetadata: executorStateMetadata,
	}, nil
}

// String returns a human-readable representation of the job runtime state
func (s *JobRuntimeState) String() string {
	if s == nil {
		return "state=<nil>"
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	var resumeStatus string
	if s.retries > 0 && s.resumedFromStage != "" {
		resumeStatus = fmt.Sprintf("resumed(from=%s,retry=%d)", s.resumedFromStage, s.retries)
	} else {
		resumeStatus = "fresh"
	}

	return fmt.Sprintf("[%s|%s|%s|trace=%d]",
		s.stage,
		s.buildState,
		resumeStatus,
		s.sentTrace)
}

func NewJobRuntimeState() *JobRuntimeState {
	now := time.Now()
	return &JobRuntimeState{
		healthCheckAt: now,
		startedAt:     now,
	}
}

func (s *JobRuntimeState) SetBuildState(state BuildRuntimeState) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// If the state is already set we don't want to go back to pending
	if state == BuildRunStatePending && s.buildState != "" {
		return
	}

	s.buildState = state
}

func (s *JobRuntimeState) GetBuildState() BuildRuntimeState {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.buildState
}

func (s *JobRuntimeState) SetStage(stage BuildStage) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.stage = stage
}

func (s *JobRuntimeState) GetStage() BuildStage {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.stage
}

func (s *JobRuntimeState) GetResumedFromStage() BuildStage {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.resumedFromStage
}

func (s *JobRuntimeState) UnsetResumedFromStage() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.resumedFromStage = ""
}

func (s *JobRuntimeState) UpdateHealth() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.healthCheckAt = time.Now()
}

func (s *JobRuntimeState) GetHealthCheckAt() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.healthCheckAt
}

func (s *JobRuntimeState) IsResumed() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.retries > 0 && s.resumedFromStage != ""
}

func (s *JobRuntimeState) Resume() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.retries++
	s.resumedFromStage = s.stage
}

func (s *JobRuntimeState) GetRetries() int {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.retries
}

func (s *JobRuntimeState) SetSentTrace(offset int64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.sentTrace = offset
}

func (s *JobRuntimeState) GetSentTrace() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.sentTrace
}

func (s *JobRuntimeState) GetStartedAt() time.Time {
	return s.startedAt
}

func (s *JobRuntimeState) SetExecutorState(state any) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.executorStateMetadata = state
}

func (s *JobRuntimeState) GetExecutorState() any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.executorStateMetadata
}
