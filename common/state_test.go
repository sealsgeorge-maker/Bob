//go:build !integration

package common

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewJobRuntimeState(t *testing.T) {
	before := time.Now()
	state := NewJobRuntimeState()
	after := time.Now()

	require.NotNil(t, state)
	assert.True(t, !state.GetHealthCheckAt().Before(before) && !state.GetHealthCheckAt().After(after))
	assert.True(t, !state.GetStartedAt().Before(before) && !state.GetStartedAt().After(after))
}

func TestJobRuntimeState_BuildState(t *testing.T) {
	tests := map[string]struct {
		initialState  BuildRuntimeState
		newState      BuildRuntimeState
		expectedState BuildRuntimeState
	}{
		"set initial state": {
			initialState:  "",
			newState:      BuildRunRuntimeRunning,
			expectedState: BuildRunRuntimeRunning,
		},
		"update to success": {
			initialState:  BuildRunRuntimeRunning,
			newState:      BuildRunRuntimeSuccess,
			expectedState: BuildRunRuntimeSuccess,
		},
		"cannot revert to pending from running": {
			initialState:  BuildRunRuntimeRunning,
			newState:      BuildRunStatePending,
			expectedState: BuildRunRuntimeRunning,
		},
		"cannot revert to pending from success": {
			initialState:  BuildRunRuntimeSuccess,
			newState:      BuildRunStatePending,
			expectedState: BuildRunRuntimeSuccess,
		},
		"can set pending when empty": {
			initialState:  "",
			newState:      BuildRunStatePending,
			expectedState: BuildRunStatePending,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			state := NewJobRuntimeState()
			if tt.initialState != "" {
				state.SetBuildState(tt.initialState)
			}

			state.SetBuildState(tt.newState)

			assert.Equal(t, tt.expectedState, state.GetBuildState())
		})
	}
}

func TestJobRuntimeState_Stage(t *testing.T) {
	state := NewJobRuntimeState()

	// Initial stage should be empty
	assert.Equal(t, BuildStage(""), state.GetStage())

	// Set and get stage
	state.SetStage(BuildStageGetSources)
	assert.Equal(t, BuildStageGetSources, state.GetStage())

	// Update stage
	state.SetStage(BuildStageAfterScript)
	assert.Equal(t, BuildStageAfterScript, state.GetStage())
}

func TestJobRuntimeState_UpdateHealth(t *testing.T) {
	state := NewJobRuntimeState()

	initialHealth := state.GetHealthCheckAt()
	time.Sleep(10 * time.Millisecond)

	state.UpdateHealth()
	updatedHealth := state.GetHealthCheckAt()

	assert.True(t, updatedHealth.After(initialHealth))
}

func TestJobRuntimeState_Resume(t *testing.T) {
	tests := map[string]struct {
		setup                    func(*JobRuntimeState)
		expectedRetries          int
		expectedResumedFromStage BuildStage
		expectedIsResumed        bool
	}{
		"first resume": {
			setup: func(s *JobRuntimeState) {
				s.SetStage(BuildStageGetSources)
			},
			expectedRetries:          1,
			expectedResumedFromStage: BuildStageGetSources,
			expectedIsResumed:        true,
		},
		"second resume": {
			setup: func(s *JobRuntimeState) {
				s.SetStage(BuildStageGetSources)
				s.Resume()
				s.SetStage(BuildStageAfterScript)
			},
			expectedRetries:          2,
			expectedResumedFromStage: BuildStageAfterScript,
			expectedIsResumed:        true,
		},
		"resume from empty stage": {
			setup: func(s *JobRuntimeState) {
				// Don't set stage
			},
			expectedRetries:          1,
			expectedResumedFromStage: "",
			expectedIsResumed:        false, // IsResumed requires both retries > 0 AND stage != ""
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			state := NewJobRuntimeState()
			tt.setup(state)

			state.Resume()

			assert.Equal(t, tt.expectedRetries, state.GetRetries())
			assert.Equal(t, tt.expectedResumedFromStage, state.GetResumedFromStage())
			assert.Equal(t, tt.expectedIsResumed, state.IsResumed())
		})
	}
}

func TestJobRuntimeState_UnsetResumedFromStage(t *testing.T) {
	state := NewJobRuntimeState()
	state.SetStage(BuildStageGetSources)
	state.Resume()

	assert.Equal(t, BuildStageGetSources, state.GetResumedFromStage())
	assert.True(t, state.IsResumed())

	state.UnsetResumedFromStage()

	assert.Equal(t, BuildStage(""), state.GetResumedFromStage())
	assert.False(t, state.IsResumed()) // IsResumed requires both retries > 0 AND stage != ""
}

func TestJobRuntimeState_SentTrace(t *testing.T) {
	state := NewJobRuntimeState()

	// Initial sent trace should be 0
	assert.Equal(t, int64(0), state.GetSentTrace())

	// Set and get sent trace
	state.SetSentTrace(1024)
	assert.Equal(t, int64(1024), state.GetSentTrace())

	// Update sent trace
	state.SetSentTrace(2048)
	assert.Equal(t, int64(2048), state.GetSentTrace())
}

func TestJobRuntimeState_ExecutorState(t *testing.T) {
	state := NewJobRuntimeState()

	// Initial executor state should be nil
	assert.Nil(t, state.GetExecutorState())

	// Set and get executor state
	executorState := map[string]interface{}{
		"pod_name": "test-pod",
		"status":   "running",
	}
	state.SetExecutorState(executorState)
	assert.Equal(t, executorState, state.GetExecutorState())

	// Update executor state
	newExecutorState := "different-state"
	state.SetExecutorState(newExecutorState)
	assert.Equal(t, newExecutorState, state.GetExecutorState())
}

func TestJobRuntimeState_ThreadSafety(t *testing.T) {
	state := NewJobRuntimeState()
	var wg sync.WaitGroup

	// Test concurrent access to various methods
	for i := range 10 {
		wg.Add(5)

		go func() {
			defer wg.Done()
			state.SetBuildState(BuildRunRuntimeRunning)
		}()

		go func() {
			defer wg.Done()
			state.SetStage(BuildStageGetSources)
		}()

		go func() {
			defer wg.Done()
			state.UpdateHealth()
		}()

		go func(i int) {
			defer wg.Done()
			state.SetSentTrace(int64(i * 100))
		}(i)

		go func() {
			defer wg.Done()
			_ = state.GetBuildState()
			_ = state.GetStage()
			_ = state.GetHealthCheckAt()
			_ = state.GetSentTrace()
		}()
	}

	wg.Wait()
	// If we get here without deadlock or race conditions, the test passes
}

func TestJobRuntimeState_EncodeDecode(t *testing.T) {
	tests := map[string]struct {
		setupState    func(*JobRuntimeState)
		validateState func(*testing.T, *JobRuntimeState)
	}{
		"encode and decode basic state": {
			setupState: func(s *JobRuntimeState) {
				s.SetStage(BuildStageResolveSecrets)
				s.SetBuildState(BuildRunRuntimeRunning)
				s.SetSentTrace(512)
			},
			validateState: func(t *testing.T, s *JobRuntimeState) {
				assert.Equal(t, BuildStageResolveSecrets, s.GetStage())
				assert.Equal(t, BuildRunRuntimeRunning, s.GetBuildState())
				assert.Equal(t, int64(512), s.GetSentTrace())
			},
		},
		"encode and decode with executor state": {
			setupState: func(s *JobRuntimeState) {
				s.SetStage(BuildStageGetSources)
				s.SetBuildState(BuildRunRuntimeRunning)
				s.SetExecutorState(map[string]string{
					"pod_name": "test-pod-123",
				})
			},
			validateState: func(t *testing.T, s *JobRuntimeState) {
				assert.Equal(t, BuildStageGetSources, s.GetStage())
				assert.Equal(t, BuildRunRuntimeRunning, s.GetBuildState())
				executorState := s.GetExecutorState()
				require.NotNil(t, executorState)

				// gob encoding preserves the original map type (map[string]string)
				switch v := executorState.(type) {
				case map[string]string:
					assert.Equal(t, "test-pod-123", v["pod_name"])
				case map[string]interface{}:
					assert.Equal(t, "test-pod-123", v["pod_name"])
				default:
					t.Fatalf("unexpected executor state type: %T", executorState)
				}
			},
		},
		"encode and decode resumed state": {
			setupState: func(s *JobRuntimeState) {
				s.SetStage(BuildStageGetSources)
				s.Resume()
				s.SetBuildState(BuildRunRuntimeRunning)
			},
			validateState: func(t *testing.T, s *JobRuntimeState) {
				// Note: resumedFromStage is not persisted in encoding
				assert.Equal(t, 1, s.GetRetries())
				assert.Equal(t, BuildStageGetSources, s.GetStage())
				assert.Equal(t, BuildRunRuntimeRunning, s.GetBuildState())
				// After decoding, resumedFromStage will be empty
				assert.Equal(t, BuildStage(""), s.GetResumedFromStage())
				assert.False(t, s.IsResumed()) // resumedFromStage is empty after decode
			},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			// Create and setup state
			originalState := NewJobRuntimeState()
			tt.setupState(originalState)

			// Encode
			encoded, err := originalState.ToEncoded()
			require.NoError(t, err)
			require.NotNil(t, encoded)

			// Decode
			decoded, err := encoded.FromEncoded()
			require.NoError(t, err)
			require.NotNil(t, decoded)

			// Validate
			tt.validateState(t, decoded)
		})
	}
}

func TestJobRuntimeState_EncodeNil(t *testing.T) {
	var state *JobRuntimeState
	encoded, err := state.ToEncoded()
	require.NoError(t, err)
	assert.Nil(t, encoded)
}

func TestEncodedJobRuntimeState_DecodeNil(t *testing.T) {
	var encoded *EncodedJobRuntimeState
	decoded, err := encoded.FromEncoded()
	require.NoError(t, err)
	assert.Nil(t, decoded)
}

// MockEncodableState is a mock state that implements JobStateToEncoded and JobStateFromEncoded
type MockEncodableState struct {
	Data string
}

type EncodedMockState struct {
	EncodedData string
}

func (m *MockEncodableState) ToEncoded() (any, error) {
	return &EncodedMockState{EncodedData: "encoded_" + m.Data}, nil
}

func (e *EncodedMockState) FromEncoded() (any, error) {
	return &MockEncodableState{Data: e.EncodedData}, nil
}

func TestJobRuntimeState_EncodeDecodeWithEncodableExecutorState(t *testing.T) {
	// Register the mock state types
	RegisterJobState(&MockEncodableState{})
	RegisterJobState(&EncodedMockState{})

	state := NewJobRuntimeState()
	state.SetStage(BuildStageGetSources)
	state.SetExecutorState(&MockEncodableState{Data: "test_data"})

	// Encode
	encoded, err := state.ToEncoded()
	require.NoError(t, err)
	require.NotNil(t, encoded)

	// Verify executor state was encoded
	encodedExecutorState, ok := encoded.ExecutorStateMetadata.(*EncodedMockState)
	require.True(t, ok)
	assert.Equal(t, "encoded_test_data", encodedExecutorState.EncodedData)

	// Decode
	decoded, err := encoded.FromEncoded()
	require.NoError(t, err)
	require.NotNil(t, decoded)

	// Verify executor state was decoded
	decodedExecutorState, ok := decoded.GetExecutorState().(*MockEncodableState)
	require.True(t, ok)
	assert.Equal(t, "encoded_test_data", decodedExecutorState.Data)
}

func TestRegisterJobState(t *testing.T) {
	type TestState struct {
		Value string
	}

	// Register a new state type
	RegisterJobState(&TestState{})

	// Registering the same type again should not cause issues
	RegisterJobState(&TestState{})

	// Verify the state is registered by attempting to use it in encoding
	state := NewJobRuntimeState()
	state.SetExecutorState(&TestState{Value: "test"})

	encoded, err := state.ToEncoded()
	require.NoError(t, err)
	require.NotNil(t, encoded)

	executorState, ok := encoded.ExecutorStateMetadata.(*TestState)
	require.True(t, ok)
	assert.Equal(t, "test", executorState.Value)
}

func TestJobRuntimeState_GetStartedAt(t *testing.T) {
	before := time.Now()
	state := NewJobRuntimeState()
	after := time.Now()

	startedAt := state.GetStartedAt()
	assert.True(t, !startedAt.Before(before) && !startedAt.After(after))

	// GetStartedAt should return the same value (immutable)
	time.Sleep(10 * time.Millisecond)
	assert.Equal(t, startedAt, state.GetStartedAt())
}

func TestJobRuntimeState_String(t *testing.T) {
	tests := []struct {
		name     string
		setup    func(*JobRuntimeState)
		expected string
	}{
		{
			name: "fresh state",
			setup: func(s *JobRuntimeState) {
				s.SetStage(BuildStageGetSources)
				s.SetBuildState(BuildRunRuntimeRunning)
				s.SetSentTrace(1500)
			},
			expected: "[get_sources|running|fresh|trace=1500]",
		},
		{
			name: "resumed state",
			setup: func(s *JobRuntimeState) {
				s.SetStage(BuildStageGetSources)
				s.SetBuildState(BuildRunRuntimeRunning)
				s.SetSentTrace(2000)
				s.Resume()
			},
			expected: "[get_sources|running|resumed(from=get_sources,retry=1)|trace=2000]",
		},
		{
			name: "nil state",
			setup: func(s *JobRuntimeState) {
				// nil state, will be passed as nil to String()
			},
			expected: "state=<nil>",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var state *JobRuntimeState
			if tt.name != "nil state" {
				state = NewJobRuntimeState()
				tt.setup(state)
			}

			result := state.String()
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestJobRuntimeState_IsResumed(t *testing.T) {
	tests := map[string]struct {
		setup    func(*JobRuntimeState)
		expected bool
	}{
		"not resumed - new state": {
			setup:    func(s *JobRuntimeState) {},
			expected: false,
		},
		"not resumed - no retries": {
			setup: func(s *JobRuntimeState) {
				s.SetStage(BuildStageGetSources)
			},
			expected: false,
		},
		"not resumed - retries but no stage": {
			setup: func(s *JobRuntimeState) {
				s.Resume() // Will set resumedFromStage to empty string
			},
			expected: false,
		},
		"resumed - has retries and stage": {
			setup: func(s *JobRuntimeState) {
				s.SetStage(BuildStageGetSources)
				s.Resume()
			},
			expected: true,
		},
		"not resumed after unset": {
			setup: func(s *JobRuntimeState) {
				s.SetStage(BuildStageGetSources)
				s.Resume()
				s.UnsetResumedFromStage()
			},
			expected: false,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			state := NewJobRuntimeState()
			tt.setup(state)
			assert.Equal(t, tt.expected, state.IsResumed())
		})
	}
}
