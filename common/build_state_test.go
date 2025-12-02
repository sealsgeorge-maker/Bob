//go:build !integration

package common

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
)

// testStatefulExecutor combines MockExecutor and MockStatefulExecutor for testing
type testStatefulExecutor struct {
	*MockExecutor
	*MockStatefulExecutor
}

func newTestStatefulExecutor(t *testing.T) *testStatefulExecutor {
	return &testStatefulExecutor{
		MockExecutor:         NewMockExecutor(t),
		MockStatefulExecutor: NewMockStatefulExecutor(t),
	}
}

type buildStateTestFixture struct {
	config      *RunnerConfig
	jobResponse *JobResponse
	build       *Build
	job         *Job
	provider    *MockExecutorProvider
	store       *MockJobStore
	trace       *MockJobTrace
	executor    *MockExecutor
	ctx         context.Context
}

func newBuildStateTestFixture(t *testing.T) *buildStateTestFixture {
	config := &RunnerConfig{Name: "test-runner"}
	jobResponse := &JobResponse{ID: 123}
	build := &Build{
		JobResponse: *jobResponse,
		Runner:      config,
	}
	job := &Job{
		JobResponse: jobResponse,
		State: &JobRuntimeState{
			buildState: BuildRunRuntimeRunning,
			stage:      BuildStagePrepare,
			startedAt:  time.Now(),
		},
	}

	return &buildStateTestFixture{
		config:      config,
		jobResponse: jobResponse,
		build:       build,
		job:         job,
		provider:    NewMockExecutorProvider(t),
		store:       NewMockJobStore(t),
		trace:       NewMockJobTrace(t),
		executor:    NewMockExecutor(t),
		ctx:         t.Context(),
	}
}

func (f *buildStateTestFixture) withResumedJob(stage BuildStage) *buildStateTestFixture {
	f.job.State.resumedFromStage = stage
	f.job.State.retries = 1
	return f
}

func (f *buildStateTestFixture) withExecutorState(state interface{}) *buildStateTestFixture {
	f.job.State.executorStateMetadata = state
	return f
}

func (f *buildStateTestFixture) expectStoreSetup() *buildStateTestFixture { //nolint:unparam
	f.provider.EXPECT().GetStore(f.config).Return(f.store, nil)
	f.store.EXPECT().Get(int64(123)).Return(f.job, nil)
	return f
}

func (f *buildStateTestFixture) expectStoreError(err error) *buildStateTestFixture {
	f.provider.EXPECT().GetStore(f.config).Return(nil, err)
	return f
}

func (f *buildStateTestFixture) expectJobError(err error) *buildStateTestFixture {
	f.provider.EXPECT().GetStore(f.config).Return(f.store, nil)
	f.store.EXPECT().Get(int64(123)).Return(nil, err)
	return f
}

func (f *buildStateTestFixture) createBuildState() (*BuildState, context.CancelFunc, error) {
	return NewBuildState(f.ctx, f.jobResponse, f.build, f.trace, f.executor, f.provider, f.config)
}

func (f *buildStateTestFixture) createBuildStateWithStatefulExecutor(se *testStatefulExecutor) (*BuildState, context.CancelFunc, error) {
	return NewBuildState(f.ctx, f.jobResponse, f.build, f.trace, se, f.provider, f.config)
}

func TestNewBuildState(t *testing.T) {
	tests := []struct {
		name            string
		setupEnv        func()
		setupFixture    func(f *buildStateTestFixture)
		expectedError   string
		expectNilResult bool
		validateResult  func(t *testing.T, bs *BuildState, cancel context.CancelFunc)
	}{
		{
			name: "fault tolerance disabled",
			setupEnv: func() {
				os.Unsetenv(featureflags.UseFaultTolerance)
			},
			setupFixture:    func(f *buildStateTestFixture) {},
			expectNilResult: true,
		},
		{
			name: "fault tolerance enabled but provider fails",
			setupEnv: func() {
				os.Setenv(featureflags.UseFaultTolerance, "true")
			},
			setupFixture: func(f *buildStateTestFixture) {
				f.expectStoreError(errors.New("store error"))
			},
			expectedError: "store error",
		},
		{
			name: "fault tolerance enabled but job get fails",
			setupEnv: func() {
				os.Setenv(featureflags.UseFaultTolerance, "true")
			},
			setupFixture: func(f *buildStateTestFixture) {
				f.expectJobError(errors.New("job not found"))
			},
			expectedError: "job not found",
		},
		{
			name: "successful build state creation",
			setupEnv: func() {
				os.Setenv(featureflags.UseFaultTolerance, "true")
			},
			setupFixture: func(f *buildStateTestFixture) {
				f.expectStoreSetup()
			},
			validateResult: func(t *testing.T, bs *BuildState, cancel context.CancelFunc) {
				require.NotNil(t, bs)
				require.NotNil(t, cancel)
				assert.Equal(t, int64(123), bs.Job.ID)
				assert.NotNil(t, bs.JobStore)
				assert.NotNil(t, bs.Ctx)
				assert.NotNil(t, bs.Build)

				// Verify that stage hooks are set up
				assert.Len(t, bs.OnBuildStageStartFns, 1)
				assert.Len(t, bs.OnBuildStageEndFns, 1)
				assert.Len(t, bs.OnBuildStageRun, 1)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.setupEnv()
			defer os.Unsetenv(featureflags.UseFaultTolerance)

			fixture := newBuildStateTestFixture(t)
			tt.setupFixture(fixture)

			bs, cancel, err := fixture.createBuildState()

			switch {
			case tt.expectedError != "":
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.expectedError)
				assert.Nil(t, bs)
				assert.Nil(t, cancel)
			case tt.expectNilResult:
				assert.NoError(t, err)
				assert.Nil(t, bs)
				assert.Nil(t, cancel)
			default:
				require.NoError(t, err)
				if tt.validateResult != nil {
					tt.validateResult(t, bs, cancel)
				}
			}

			if cancel != nil {
				cancel()
			}
		})
	}
}

func TestBuildState_StageHooks(t *testing.T) {
	os.Setenv(featureflags.UseFaultTolerance, "true")
	defer os.Unsetenv(featureflags.UseFaultTolerance)

	t.Run("OnBuildStageStart - prepare stage with non-stateful executor", func(t *testing.T) {
		fixture := newBuildStateTestFixture(t)
		fixture.expectStoreSetup()

		bs, cancel, err := fixture.createBuildState()
		require.NoError(t, err)
		defer cancel()

		err = bs.OnBuildStageStartFns.Call(BuildStagePrepare)
		assert.NoError(t, err)
	})

	t.Run("OnBuildStageStart - stateful executor with no existing state", func(t *testing.T) {
		fixture := newBuildStateTestFixture(t)
		fixture.expectStoreSetup()

		statefulExecutor := newTestStatefulExecutor(t)
		statefulExecutor.MockStatefulExecutor.EXPECT().GetState().Return(map[string]interface{}{"test": "state"})

		bs, cancel, err := fixture.createBuildStateWithStatefulExecutor(statefulExecutor)
		require.NoError(t, err)
		defer cancel()

		err = bs.OnBuildStageStartFns.Call(BuildStagePrepare)
		assert.NoError(t, err)
	})

	t.Run("OnBuildStageStart - stateful executor with existing state", func(t *testing.T) {
		existingState := map[string]interface{}{"existing": "state"}
		fixture := newBuildStateTestFixture(t)
		fixture.withExecutorState(existingState).expectStoreSetup()

		statefulExecutor := newTestStatefulExecutor(t)
		statefulExecutor.MockStatefulExecutor.EXPECT().SetState(existingState).Return(true)

		bs, cancel, err := fixture.createBuildStateWithStatefulExecutor(statefulExecutor)
		require.NoError(t, err)
		defer cancel()

		err = bs.OnBuildStageStartFns.Call(BuildStagePrepare)
		assert.NoError(t, err)
	})

	t.Run("OnBuildStageStart - stateful executor with failed state restoration", func(t *testing.T) {
		existingState := map[string]interface{}{"existing": "state"}
		fixture := newBuildStateTestFixture(t)
		fixture.withExecutorState(existingState).expectStoreSetup()

		statefulExecutor := newTestStatefulExecutor(t)
		statefulExecutor.MockStatefulExecutor.EXPECT().SetState(existingState).Return(false)

		bs, cancel, err := fixture.createBuildStateWithStatefulExecutor(statefulExecutor)
		require.NoError(t, err)
		defer cancel()

		err = bs.OnBuildStageStartFns.Call(BuildStagePrepare)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "failed to restore executor state")
	})

	t.Run("OnBuildStageStart - resumed job skips completed stages", func(t *testing.T) {
		fixture := newBuildStateTestFixture(t)
		fixture.withResumedJob(BuildStageGetSources).expectStoreSetup()
		fixture.job.State.stage = BuildStageGetSources

		bs, cancel, err := fixture.createBuildState()
		require.NoError(t, err)
		defer cancel()

		// Test skipping completed stage
		err = bs.OnBuildStageStartFns.Call(BuildStagePrepare)
		assert.Equal(t, ErrSkipBuildStage, err)

		// Test reaching resume point
		err = bs.OnBuildStageStartFns.Call(BuildStageGetSources)
		assert.NoError(t, err)
	})

	t.Run("OnBuildStageEnd - unsets resumed from stage", func(t *testing.T) {
		fixture := newBuildStateTestFixture(t)
		fixture.withResumedJob(BuildStageGetSources).expectStoreSetup()
		fixture.job.State.stage = BuildStageGetSources

		bs, cancel, err := fixture.createBuildState()
		require.NoError(t, err)
		defer cancel()

		// Verify resumed from stage is set initially
		assert.Equal(t, BuildStageGetSources, bs.Job.State.GetResumedFromStage())

		// Call stage end hook
		err = bs.OnBuildStageEndFns.Call(BuildStageGetSources)
		assert.NoError(t, err)

		// Verify resumed from stage is unset
		assert.Equal(t, BuildStage(""), bs.Job.State.GetResumedFromStage())
	})

	t.Run("OnBuildStageRun - enables trace", func(t *testing.T) {
		fixture := newBuildStateTestFixture(t)
		fixture.expectStoreSetup()
		fixture.trace.EXPECT().Enable()

		bs, cancel, err := fixture.createBuildState()
		require.NoError(t, err)
		defer cancel()

		err = bs.OnBuildStageRun.Call(BuildStageGetSources)
		assert.NoError(t, err)
	})
}

func TestBuildState_StageAndStateAccessors(t *testing.T) {
	os.Setenv(featureflags.UseFaultTolerance, "true")
	defer os.Unsetenv(featureflags.UseFaultTolerance)

	fixture := newBuildStateTestFixture(t)
	fixture.expectStoreSetup()

	bs, cancel, err := fixture.createBuildState()
	require.NoError(t, err)
	defer cancel()

	t.Run("stage accessors", func(t *testing.T) {
		assert.Equal(t, BuildStagePrepare, bs.currentStage())

		bs.setCurrentStage(BuildStageGetSources)
		assert.Equal(t, BuildStageGetSources, bs.currentStage())
		assert.Equal(t, BuildStageGetSources, bs.Job.State.GetStage())
	})

	t.Run("state accessors", func(t *testing.T) {
		assert.Equal(t, BuildRunRuntimeRunning, bs.currentState())

		bs.setCurrentState(BuildRunRuntimeFailed)
		assert.Equal(t, BuildRunRuntimeFailed, bs.currentState())
		assert.Equal(t, BuildRunRuntimeFailed, bs.Job.State.GetBuildState())
	})
}

func TestBuildState_GetBuildContextTimeout(t *testing.T) {
	tests := []struct {
		name         string
		buildTimeout time.Duration
		startedAt    time.Time
		isResumed    bool
		expectedMin  time.Duration
		expectedMax  time.Duration
	}{
		{
			name:         "fresh job - full timeout",
			buildTimeout: 60 * time.Minute,
			startedAt:    time.Now(),
			isResumed:    false,
			expectedMin:  59 * time.Minute,
			expectedMax:  60 * time.Minute,
		},
		{
			name:         "resumed job - reduced timeout",
			buildTimeout: 60 * time.Minute,
			startedAt:    time.Now().Add(-30 * time.Minute),
			isResumed:    true,
			expectedMin:  29 * time.Minute,
			expectedMax:  31 * time.Minute,
		},
		{
			name:         "resumed job - nearly expired",
			buildTimeout: 60 * time.Minute,
			startedAt:    time.Now().Add(-59 * time.Minute),
			isResumed:    true,
			expectedMin:  0,
			expectedMax:  2 * time.Minute,
		},
	}

	os.Setenv(featureflags.UseFaultTolerance, "true")
	defer os.Unsetenv(featureflags.UseFaultTolerance)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fixture := newBuildStateTestFixture(t)

			// Set timeout on JobResponse first
			fixture.jobResponse.RunnerInfo = RunnerInfo{Timeout: int(tt.buildTimeout.Seconds())}

			// Update Build to use the JobResponse data - this ensures the timeout is properly set
			fixture.build.JobResponse = *fixture.jobResponse
			fixture.build.RunnerInfo = fixture.jobResponse.RunnerInfo

			fixture.job.State.startedAt = tt.startedAt

			if tt.isResumed {
				fixture.withResumedJob(BuildStagePrepare)
			}

			fixture.expectStoreSetup()

			bs, cancel, err := fixture.createBuildState()
			require.NoError(t, err)
			defer cancel()

			timeout := bs.GetBuildContextTimeout()
			assert.GreaterOrEqual(t, timeout, tt.expectedMin, "timeout should be at least %v", tt.expectedMin)
			assert.LessOrEqual(t, timeout, tt.expectedMax, "timeout should be at most %v", tt.expectedMax)
		})
	}
}

func TestBuildState_initializeJobExecutorState(t *testing.T) {
	config := &RunnerConfig{Name: "test-runner"}
	jobResponse := &JobResponse{ID: 123}
	build := &Build{
		JobResponse: *jobResponse,
		Runner:      config,
	}

	t.Run("non-stateful executor", func(t *testing.T) {
		bs := &BuildState{
			Build: build,
			Job: &Job{
				JobResponse: &JobResponse{ID: 123},
				State:       &JobRuntimeState{},
			},
		}

		executor := NewMockExecutor(t)
		err := bs.initializeJobExecutorState(executor)
		assert.NoError(t, err)
	})

	t.Run("stateful executor - no existing state", func(t *testing.T) {
		bs := &BuildState{
			Build: build,
			Job: &Job{
				JobResponse: &JobResponse{ID: 123},
				State:       &JobRuntimeState{},
			},
		}

		statefulExecutor := newTestStatefulExecutor(t)
		expectedState := map[string]interface{}{"new": "state"}
		statefulExecutor.MockStatefulExecutor.EXPECT().GetState().Return(expectedState)

		err := bs.initializeJobExecutorState(statefulExecutor)
		assert.NoError(t, err)
		assert.Equal(t, expectedState, bs.Job.State.GetExecutorState())
	})

	t.Run("stateful executor - restore existing state successfully", func(t *testing.T) {
		existingState := map[string]interface{}{"existing": "state"}
		bs := &BuildState{
			Build: build,
			Job: &Job{
				JobResponse: &JobResponse{ID: 123},
				State: &JobRuntimeState{
					executorStateMetadata: existingState,
				},
			},
		}

		statefulExecutor := newTestStatefulExecutor(t)
		statefulExecutor.MockStatefulExecutor.EXPECT().SetState(existingState).Return(true)

		err := bs.initializeJobExecutorState(statefulExecutor)
		assert.NoError(t, err)
	})

	t.Run("stateful executor - restore existing state fails", func(t *testing.T) {
		existingState := map[string]interface{}{"existing": "state"}
		bs := &BuildState{
			Build: build,
			Job: &Job{
				JobResponse: &JobResponse{ID: 123},
				State: &JobRuntimeState{
					executorStateMetadata: existingState,
				},
			},
		}

		statefulExecutor := newTestStatefulExecutor(t)
		statefulExecutor.MockStatefulExecutor.EXPECT().SetState(existingState).Return(false)

		err := bs.initializeJobExecutorState(statefulExecutor)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "failed to restore executor state")
	})
}
