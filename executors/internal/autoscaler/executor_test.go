//go:build !integration

package autoscaler

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"gitlab.com/gitlab-org/fleeting/taskscaler/mocks"
	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
	"gitlab.com/gitlab-org/gitlab-runner/session/terminal"
	"gitlab.com/gitlab-org/gitlab-runner/steps"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestPrepare(t *testing.T) {
	const (
		runnerToken            = "abcdefgh"
		acqRefKey              = "foobar"
		instanceAcquireTimeout = 3 * time.Second
	)

	tests := map[string]struct {
		executorData interface{}
		retry        bool
		setupFn      func(t *testing.T, cfg *common.RunnerConfig)
		assertFn     func(t *testing.T, ts *mocks.Taskscaler, me *common.MockExecutor)
		checkErrFn   func(t *testing.T, err error)
	}{
		"no acquisition ref": {
			executorData: nil,
			retry:        false,
			setupFn:      nil,
			assertFn:     func(t *testing.T, ts *mocks.Taskscaler, me *common.MockExecutor) {},
			checkErrFn: func(t *testing.T, err error) {
				require.Error(t, err, "no acquisition data")
			},
		},
		"new acquisition": {
			executorData: &acquisitionRef{key: acqRefKey},
			retry:        false,
			setupFn:      nil,
			assertFn: func(t *testing.T, ts *mocks.Taskscaler, me *common.MockExecutor) {
				ts.EXPECT().Acquire(mock.Anything, acqRefKey).Return(mocks.NewAcquisition(t), nil).Once()
				me.On("Prepare", mock.Anything).Return(nil).Once()
			},
			checkErrFn: func(t *testing.T, err error) {
				require.NoError(t, err)
			},
		},
		"retry acquisition should Prepare twice": {
			executorData: &acquisitionRef{key: acqRefKey},
			retry:        true,
			setupFn:      nil,
			assertFn: func(t *testing.T, ts *mocks.Taskscaler, me *common.MockExecutor) {
				ts.EXPECT().Acquire(mock.Anything, acqRefKey).Return(mocks.NewAcquisition(t), nil).Once()
				me.On("Prepare", mock.Anything).Return(nil).Twice()
			},
			checkErrFn: func(t *testing.T, err error) {
				require.NoError(t, err)
			},
		},
		"acquire failed due to timeout": {
			executorData: &acquisitionRef{key: acqRefKey},
			retry:        false,
			setupFn: func(t *testing.T, cfg *common.RunnerConfig) {
				cfg.Autoscaler = &common.AutoscalerConfig{InstanceAcquireTimeout: instanceAcquireTimeout}
			},
			assertFn: func(t *testing.T, ts *mocks.Taskscaler, me *common.MockExecutor) {
				ts.EXPECT().Acquire(mock.Anything, acqRefKey).Return(mocks.NewAcquisition(t), context.DeadlineExceeded).Once()
			},
			checkErrFn: func(t *testing.T, err error) {
				assert.Contains(t, err.Error(), fmt.Sprintf("unable to acquire instance within the configured timeout of %s", instanceAcquireTimeout))
			},
		},
		"acquire failed": {
			executorData: &acquisitionRef{key: acqRefKey},
			retry:        false,
			setupFn:      nil,
			assertFn: func(t *testing.T, ts *mocks.Taskscaler, me *common.MockExecutor) {
				ts.EXPECT().Acquire(mock.Anything, acqRefKey).Return(mocks.NewAcquisition(t), assert.AnError).Once()
			},
			checkErrFn: func(t *testing.T, err error) {
				require.ErrorIs(t, err, assert.AnError)
			},
		},
	}

	for tn, tc := range tests {
		t.Run(tn, func(t *testing.T) {
			runnerCfg := &common.RunnerConfig{}
			runnerCfg.Token = runnerToken
			runnerCfg.ID = 101
			runnerCfg.SystemID = "sys-1"
			if tc.setupFn != nil {
				tc.setupFn(t, runnerCfg)
			}

			ts := mocks.NewTaskscaler(t)
			ep := common.NewMockExecutorProvider(t)
			me := common.NewMockExecutor(t)

			p := New(ep, Config{}).(*provider)
			p.taskscalerNew = mockTaskscalerNew(ts, false)
			p.fleetingRunPlugin = mockFleetingRunPlugin(false)

			p.scalers = map[string]scaler{
				runnerToken: {internal: ts, shutdown: func(_ context.Context) {}},
			}

			tc.assertFn(t, ts, me)

			e := &executor{
				Executor: me,
				provider: p,
				build: &common.Build{
					Runner:       runnerCfg,
					ExecutorData: tc.executorData,
				},
				config: *runnerCfg,
			}

			err := e.Prepare(common.ExecutorPrepareOptions{
				Config:  runnerCfg,
				Context: t.Context(),
				Build:   e.build,
			})

			if !tc.retry {
				tc.checkErrFn(t, err)
			} else {
				err := e.Prepare(common.ExecutorPrepareOptions{
					Config:  runnerCfg,
					Context: t.Context(),
					Build:   e.build,
				})

				tc.checkErrFn(t, err)
			}
		})
	}
}

// mockDockerExecutor implements InteractiveTerminal and Connector.
type mockDockerExecutor struct {
	*common.MockExecutor
	*terminal.MockInteractiveTerminal
	*steps.MockConnector
}

func TestMachineExecutor_WithoutInteractiveTerminal(t *testing.T) {
	e := executor{
		Executor: common.NewMockExecutor(t),
	}

	conn, err := e.TerminalConnect()
	assert.Error(t, err)
	assert.Nil(t, conn)
}

func TestMachineExecutor_WithoutConnector(t *testing.T) {
	e := executor{
		Executor: common.NewMockExecutor(t),
	}

	conn, err := e.Connect(t.Context())
	assert.ErrorIs(t, err, common.ExecutorStepRunnerConnectNotSupported)
	assert.Nil(t, conn)
}

func TestMachineExecutor_WithInteractiveTerminal(t *testing.T) {
	mock := mockDockerExecutor{
		MockExecutor:            common.NewMockExecutor(t),
		MockInteractiveTerminal: terminal.NewMockInteractiveTerminal(t),
	}
	e := executor{
		Executor: &mock,
	}

	mock.MockInteractiveTerminal.EXPECT().TerminalConnect().Return(terminal.NewMockConn(t), nil).Once()

	conn, err := e.TerminalConnect()
	assert.NoError(t, err)
	assert.NotNil(t, conn)
}

func TestMachineExecutor_Connect(t *testing.T) {
	mock := mockDockerExecutor{
		MockExecutor:  common.NewMockExecutor(t),
		MockConnector: steps.NewMockConnector(t),
	}
	e := executor{
		Executor: &mock,
	}

	mock.MockConnector.EXPECT().Connect(t.Context()).Return(nil, nil).Once()

	_, err := e.Connect(t.Context())
	assert.NoError(t, err)
}

// createTestBuild creates a *common.Build with the given feature flag state and suspend options.
func createTestBuild(ffEnabled bool, opts spec.SuspendOptions) *common.Build {
	build := &common.Build{
		Runner: &common.RunnerConfig{
			RunnerSettings: common.RunnerSettings{
				FeatureFlags: map[string]bool{
					featureflags.SuspendableEnvironments: ffEnabled,
				},
			},
		},
	}
	build.Job.SuspendOptions = opts
	return build
}

func TestShouldSuspend(t *testing.T) {
	tests := []struct {
		name      string
		ffEnabled bool
		opts      spec.SuspendOptions
		jobState  common.BuildRuntimeState
		expected  bool
	}{
		{
			name:      "FF off, SuspendOnSuccess set",
			ffEnabled: false,
			opts:      spec.SuspendOptions{SuspendOnSuccess: true},
			jobState:  common.BuildRunRuntimeSuccess,
			expected:  false,
		},
		{
			name:      "FF on, SuspendOnSuccess true, job succeeded",
			ffEnabled: true,
			opts:      spec.SuspendOptions{SuspendOnSuccess: true},
			jobState:  common.BuildRunRuntimeSuccess,
			expected:  true,
		},
		{
			name:      "FF on, SuspendOnSuccess true, job failed",
			ffEnabled: true,
			opts:      spec.SuspendOptions{SuspendOnSuccess: true},
			jobState:  common.BuildRunRuntimeFailed,
			expected:  false,
		},
		{
			name:      "FF on, SuspendOnFailure true, job failed",
			ffEnabled: true,
			opts:      spec.SuspendOptions{SuspendOnFailure: true},
			jobState:  common.BuildRunRuntimeFailed,
			expected:  true,
		},
		{
			name:      "FF on, SuspendOnFailure true, job succeeded",
			ffEnabled: true,
			opts:      spec.SuspendOptions{SuspendOnFailure: true},
			jobState:  common.BuildRunRuntimeSuccess,
			expected:  false,
		},
		{
			name:      "FF on, both set, job succeeded",
			ffEnabled: true,
			opts:      spec.SuspendOptions{SuspendOnSuccess: true, SuspendOnFailure: true},
			jobState:  common.BuildRunRuntimeSuccess,
			expected:  true,
		},
		{
			name:      "FF on, both set, job failed",
			ffEnabled: true,
			opts:      spec.SuspendOptions{SuspendOnSuccess: true, SuspendOnFailure: true},
			jobState:  common.BuildRunRuntimeFailed,
			expected:  true,
		},
		{
			name:      "FF on, neither set",
			ffEnabled: true,
			opts:      spec.SuspendOptions{},
			jobState:  common.BuildRunRuntimeSuccess,
			expected:  false,
		},
		{
			name:      "FF on, SuspendOnFailure true, job cancelled",
			ffEnabled: true,
			opts:      spec.SuspendOptions{SuspendOnFailure: true},
			jobState:  common.BuildRunRuntimeCanceled,
			expected:  false,
		},
		{
			name:      "FF on, both set, job cancelled",
			ffEnabled: true,
			opts:      spec.SuspendOptions{SuspendOnSuccess: true, SuspendOnFailure: true},
			jobState:  common.BuildRunRuntimeCanceled,
			expected:  false,
		},
		{
			name:      "FF on, SuspendOnFailure true, job timedout",
			ffEnabled: true,
			opts:      spec.SuspendOptions{SuspendOnFailure: true},
			jobState:  common.BuildRunRuntimeTimedout,
			expected:  false,
		},
		{
			name:      "FF on, SuspendOnFailure true, job terminated",
			ffEnabled: true,
			opts:      spec.SuspendOptions{SuspendOnFailure: true},
			jobState:  common.BuildRunRuntimeTerminated,
			expected:  false,
		},
		{
			name:      "FF on, both set, job timedout",
			ffEnabled: true,
			opts:      spec.SuspendOptions{SuspendOnSuccess: true, SuspendOnFailure: true},
			jobState:  common.BuildRunRuntimeTimedout,
			expected:  false,
		},
		{
			name:      "FF on, both set, job terminated",
			ffEnabled: true,
			opts:      spec.SuspendOptions{SuspendOnSuccess: true, SuspendOnFailure: true},
			jobState:  common.BuildRunRuntimeTerminated,
			expected:  false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			build := createTestBuild(tc.ffEnabled, tc.opts)
			result := shouldSuspend(build, tc.jobState)
			assert.Equal(t, tc.expected, result)
		})
	}
}

func TestGetResumeKey(t *testing.T) {
	t.Run("FF off", func(t *testing.T) {
		build := createTestBuild(false, spec.SuspendOptions{
			EnvironmentKey: `runner-1/acquisition-key="abc"`,
		})
		assert.Empty(t, getResumeKey(build))
	})

	t.Run("FF on with key", func(t *testing.T) {
		build := createTestBuild(true, spec.SuspendOptions{
			EnvironmentKey: `runner-1/acquisition-key="abc"`,
		})
		assert.Equal(t, `runner-1/acquisition-key="abc"`, getResumeKey(build))
	})

	t.Run("FF on without key", func(t *testing.T) {
		build := createTestBuild(true, spec.SuspendOptions{})
		assert.Empty(t, getResumeKey(build))
	})
}

func TestValidateSuspension_NilScaler(t *testing.T) {
	runnerCfg := &common.RunnerConfig{}
	runnerCfg.Token = "test-token"

	ep := common.NewMockExecutorProvider(t)
	p := New(ep, Config{}).(*provider)
	p.taskscalerNew = mockTaskscalerNew(nil, false)
	p.fleetingRunPlugin = mockFleetingRunPlugin(false)
	// scalers map is empty, so getRunnerTaskscaler returns nil
	p.scalers = map[string]scaler{}

	build := createTestBuild(true, spec.SuspendOptions{
		SuspendOnSuccess: true,
	})
	build.Runner.Token = "test-token"

	e := &executor{
		provider: p,
		build:    build,
		config:   *runnerCfg,
	}

	err := e.validateSuspension(common.ExecutorPrepareOptions{
		Config: runnerCfg,
		Build:  build,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not initialized")
}

func TestValidateSuspension_NoCapability(t *testing.T) {
	const runnerToken = "test-token-cap"

	runnerCfg := &common.RunnerConfig{}
	runnerCfg.Token = runnerToken

	ts := mocks.NewTaskscaler(t)
	ts.EXPECT().HasCapability(mock.Anything).Return(false).Once()

	ep := common.NewMockExecutorProvider(t)
	p := New(ep, Config{}).(*provider)
	p.taskscalerNew = mockTaskscalerNew(ts, false)
	p.fleetingRunPlugin = mockFleetingRunPlugin(false)
	p.scalers = map[string]scaler{
		runnerToken: {internal: ts, shutdown: func(_ context.Context) {}},
	}

	build := createTestBuild(true, spec.SuspendOptions{
		SuspendOnSuccess: true,
	})
	build.Runner.Token = runnerToken

	e := &executor{
		provider: p,
		build:    build,
		config:   *runnerCfg,
	}

	err := e.validateSuspension(common.ExecutorPrepareOptions{
		Config: runnerCfg,
		Build:  build,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does not support")
}

func TestValidateSuspension_NoSuspendVars(t *testing.T) {
	runnerCfg := &common.RunnerConfig{}
	runnerCfg.Token = "test-token"

	ep := common.NewMockExecutorProvider(t)
	p := New(ep, Config{}).(*provider)
	p.taskscalerNew = mockTaskscalerNew(nil, false)
	p.fleetingRunPlugin = mockFleetingRunPlugin(false)
	p.scalers = map[string]scaler{}

	build := createTestBuild(true, spec.SuspendOptions{})
	build.Runner.Token = "test-token"

	e := &executor{
		provider: p,
		build:    build,
		config:   *runnerCfg,
	}

	err := e.validateSuspension(common.ExecutorPrepareOptions{
		Config: runnerCfg,
		Build:  build,
	})
	assert.NoError(t, err, "no suspend variables means no validation needed")
}

func TestValidateSuspension_FFOff(t *testing.T) {
	runnerCfg := &common.RunnerConfig{}
	runnerCfg.Token = "test-token"

	ep := common.NewMockExecutorProvider(t)
	p := New(ep, Config{}).(*provider)
	p.taskscalerNew = mockTaskscalerNew(nil, false)
	p.fleetingRunPlugin = mockFleetingRunPlugin(false)
	p.scalers = map[string]scaler{}

	build := createTestBuild(false, spec.SuspendOptions{
		SuspendOnSuccess: true,
	})
	build.Runner.Token = "test-token"

	e := &executor{
		provider: p,
		build:    build,
		config:   *runnerCfg,
	}

	err := e.validateSuspension(common.ExecutorPrepareOptions{
		Config: runnerCfg,
		Build:  build,
	})
	assert.NoError(t, err, "FF off should skip validation entirely")
}

// Integration test note: The full Finish() → handleSuspend() → provider.Suspend() →
// scaler.Suspend() → ResumeKey.String() → trace.Suspend() path requires a
// fully initialized provider with a real taskscaler. This path is verified
// through E2E testing. Unit tests here cover the decision logic (shouldSuspend,
// getResumeKey, validateSuspension) and the utility functions (ParseAutoscalerResumeKey).

func TestGetResumeKeyEmptyValue(t *testing.T) {
	build := createTestBuild(true, spec.SuspendOptions{
		EnvironmentKey: "",
	})
	assert.Empty(t, getResumeKey(build))
}

func TestProviderSuspend(t *testing.T) {
	const runnerToken = "suspend-tok"
	const runnerID = int64(101)
	const systemID = "sys-1"

	ts := mocks.NewTaskscaler(t)
	ep := common.NewMockExecutorProvider(t)
	p := New(ep, Config{}).(*provider)
	p.taskscalerNew = mockTaskscalerNew(ts, false)
	p.fleetingRunPlugin = mockFleetingRunPlugin(false)
	p.scalers = map[string]scaler{
		runnerToken: {internal: ts, shutdown: func(_ context.Context) {}},
	}

	runnerCfg := &common.RunnerConfig{}
	runnerCfg.Token = runnerToken
	runnerCfg.ID = runnerID
	runnerCfg.SystemID = systemID

	acqKey := "acq-key-12345"
	ref := &acquisitionRef{key: acqKey}

	trace := common.NewMockJobTrace(t)

	// Expect scaler.Suspend to be called with the acquisition key
	ts.EXPECT().Suspend(acqKey).Return(nil).Once()

	// Expect trace.Suspend to be called with a resume key containing the runner ID and acquisition key
	trace.EXPECT().Suspend(mock.MatchedBy(func(resumeKey string) bool {
		rk, _, err := ParseAutoscalerResumeKey(resumeKey)
		if err != nil {
			return false
		}
		return rk.RunnerID == runnerID && rk.AcquisitionKey == acqKey
	})).Return(nil).Once()

	p.Suspend(runnerCfg, ref, trace, nil)
}

func TestProviderSuspend_ScalerError(t *testing.T) {
	const runnerToken = "suspend-err"
	const runnerID = int64(101)
	const systemID = "sys-1"

	ts := mocks.NewTaskscaler(t)
	ep := common.NewMockExecutorProvider(t)
	p := New(ep, Config{}).(*provider)
	p.taskscalerNew = mockTaskscalerNew(ts, false)
	p.fleetingRunPlugin = mockFleetingRunPlugin(false)
	p.scalers = map[string]scaler{
		runnerToken: {internal: ts, shutdown: func(_ context.Context) {}},
	}

	runnerCfg := &common.RunnerConfig{}
	runnerCfg.Token = runnerToken
	runnerCfg.ID = runnerID
	runnerCfg.SystemID = systemID

	acqKey := "acq-key-fail"
	ref := &acquisitionRef{key: acqKey}

	trace := common.NewMockJobTrace(t)

	// Suspend fails, so Release should be called instead
	ts.EXPECT().Suspend(acqKey).Return(fmt.Errorf("suspend failed")).Once()
	ts.EXPECT().Release(acqKey).Return().Once()

	// trace.Write should be called with a warning message
	trace.EXPECT().Write(mock.MatchedBy(func(p []byte) bool {
		return strings.Contains(string(p), "WARNING") && strings.Contains(string(p), "suspend failed")
	})).Return(0, nil).Once()

	// trace.Suspend should NOT be called
	p.Suspend(runnerCfg, ref, trace, nil)
}

func TestProviderSuspend_WithContainerID(t *testing.T) {
	const runnerToken = "suspend-cid"
	const runnerID = int64(101)
	const systemID = "sys-1"

	ts := mocks.NewTaskscaler(t)
	ep := common.NewMockExecutorProvider(t)
	p := New(ep, Config{}).(*provider)
	p.taskscalerNew = mockTaskscalerNew(ts, false)
	p.fleetingRunPlugin = mockFleetingRunPlugin(false)
	p.scalers = map[string]scaler{
		runnerToken: {internal: ts, shutdown: func(_ context.Context) {}},
	}

	runnerCfg := &common.RunnerConfig{}
	runnerCfg.Token = runnerToken
	runnerCfg.ID = runnerID
	runnerCfg.SystemID = systemID

	acqKey := "acq-key-container"
	containerID := "abc123def456"
	ref := &acquisitionRef{
		key: acqKey,
	}

	trace := common.NewMockJobTrace(t)

	ts.EXPECT().Suspend(acqKey).Return(nil).Once()

	trace.EXPECT().Suspend(mock.MatchedBy(func(resumeKey string) bool {
		rk, execFields, err := ParseAutoscalerResumeKey(resumeKey)
		if err != nil {
			return false
		}
		return rk.RunnerID == runnerID && rk.AcquisitionKey == acqKey && execFields["container-id"] == containerID
	})).Return(nil).Once()

	execData := &testResumeData{fields: map[string]string{"container-id": containerID}}
	p.Suspend(runnerCfg, ref, trace, execData)
}

type plainMockExecutor struct {
	common.Executor
	finished bool
}

func (m *plainMockExecutor) Finish(_ error) {
	m.finished = true
}

func TestFinishDelegates(t *testing.T) {
	inner := &plainMockExecutor{}
	acqRef := &acquisitionRef{}
	build := &common.Build{}
	build.ExecutorData = acqRef

	e := &executor{
		Executor: inner,
		build:    build,
	}

	e.Finish(nil)

	assert.True(t, inner.finished)
}

// TestReleaseCallsSuspend_NonSuspendPath verifies that Release() calls
// scaler.Release (not suspend) when shouldSuspend returns false.
func TestReleaseCallsSuspend_NonSuspendPath(t *testing.T) {
	const runnerToken = "release-sus"

	ts := mocks.NewTaskscaler(t)
	ep := common.NewMockExecutorProvider(t)
	p := New(ep, Config{}).(*provider)
	p.taskscalerNew = mockTaskscalerNew(ts, false)
	p.fleetingRunPlugin = mockFleetingRunPlugin(false)
	p.scalers = map[string]scaler{
		runnerToken: {internal: ts, shutdown: func(_ context.Context) {}},
	}

	runnerCfg := &common.RunnerConfig{}
	runnerCfg.Token = runnerToken

	acqKey := "acq-key-release"
	trace := common.NewMockJobTrace(t)

	build := createTestBuild(true, spec.SuspendOptions{
		SuspendOnSuccess: true,
	})
	build.Runner.Token = runnerToken
	build.Trace = trace

	acq := mocks.NewAcquisition(t)
	ref := &acquisitionRef{
		key:   acqKey,
		acq:   acq,
		build: build,
	}

	// Release() now always calls scaler.Release when acq is set
	ts.EXPECT().Release(acqKey).Return().Once()

	p.Release(runnerCfg, ref)
}

// TestReleaseCallsSuspend_SuspendPath tests the Suspend() method directly,
// which is the code path executor.Finish() delegates to via handleSuspend().
func TestReleaseCallsSuspend_SuspendPath(t *testing.T) {
	const runnerToken = "release-sp"
	const runnerID = int64(101)
	const systemID = "sys-1"

	ts := mocks.NewTaskscaler(t)
	ep := common.NewMockExecutorProvider(t)
	p := New(ep, Config{}).(*provider)
	p.taskscalerNew = mockTaskscalerNew(ts, false)
	p.fleetingRunPlugin = mockFleetingRunPlugin(false)
	p.scalers = map[string]scaler{
		runnerToken: {internal: ts, shutdown: func(_ context.Context) {}},
	}

	runnerCfg := &common.RunnerConfig{}
	runnerCfg.Token = runnerToken
	runnerCfg.ID = runnerID
	runnerCfg.SystemID = systemID

	acqKey := "acq-key-suspend-path"
	trace := common.NewMockJobTrace(t)

	build := createTestBuild(true, spec.SuspendOptions{
		SuspendOnSuccess: true,
	})
	build.Runner.Token = runnerToken
	build.Trace = trace

	acq := mocks.NewAcquisition(t)
	ref := &acquisitionRef{
		key:   acqKey,
		acq:   acq,
		build: build,
	}

	ts.EXPECT().Suspend(acqKey).Return(nil).Once()
	trace.EXPECT().Suspend(mock.MatchedBy(func(resumeKey string) bool {
		rk, _, err := ParseAutoscalerResumeKey(resumeKey)
		if err != nil {
			return false
		}
		return rk.RunnerID == runnerID && rk.AcquisitionKey == acqKey
	})).Return(nil).Once()

	p.Suspend(runnerCfg, ref, trace, nil)
}

func TestPrepareResume_UnreservesNewKey(t *testing.T) {
	const (
		runnerToken    = "test-token-resume"
		runnerID       = int64(101)
		systemID       = "sys-1"
		newKey         = "test-token-new-key-123"
		suspendedKey   = "test-token-suspended-key-456"
		resumeKeyValue = "101/sys-1/acquisition-key=\"test-token-suspended-key-456\""
	)

	ts := mocks.NewTaskscaler(t)
	ep := common.NewMockExecutorProvider(t)
	me := common.NewMockExecutor(t)

	p := New(ep, Config{}).(*provider)
	p.taskscalerNew = mockTaskscalerNew(ts, false)
	p.fleetingRunPlugin = mockFleetingRunPlugin(false)
	p.scalers = map[string]scaler{
		runnerToken: {internal: ts, shutdown: func(_ context.Context) {}},
	}

	// The key assertion: Unreserve is called with the NEW key (from provider.Acquire),
	// not the suspended key. This prevents the orphaned reservation.
	ts.EXPECT().Unreserve(newKey).Once()

	// Resume is called with the SUSPENDED key (from the resume key)
	mockAcq := mocks.NewAcquisition(t)
	mockAcq.EXPECT().InstanceID().Return("i-123").Maybe()
	ts.EXPECT().HasCapability(mock.Anything).Return(true).Once()
	ts.EXPECT().Resume(mock.Anything, suspendedKey).Return(mockAcq, nil).Once()
	me.On("Prepare", mock.Anything).Return(nil).Once()

	build := createTestBuild(true, spec.SuspendOptions{
		EnvironmentKey: resumeKeyValue,
	})
	runnerCfg := build.Runner
	runnerCfg.Token = runnerToken
	runnerCfg.ID = runnerID
	runnerCfg.SystemID = systemID
	build.ExecutorData = &acquisitionRef{key: newKey}

	e := &executor{
		Executor: me,
		provider: p,
		build:    build,
		config:   *runnerCfg,
	}

	err := e.Prepare(common.ExecutorPrepareOptions{
		Config:  runnerCfg,
		Context: t.Context(),
		Build:   build,
	})
	require.NoError(t, err)
}

func TestSuspendOptionsDeserialization(t *testing.T) {
	jsonPayload := `{
		"id": 10,
		"token": "test-token",
		"suspend_options": {
			"suspend_on_success": true,
			"suspend_on_failure": false,
			"environment_key": "runner-1/acquisition-key=\"abc-123\""
		}
	}`

	var job spec.Job
	err := json.Unmarshal([]byte(jsonPayload), &job)
	require.NoError(t, err)

	assert.True(t, job.SuspendOptions.SuspendOnSuccess)
	assert.False(t, job.SuspendOptions.SuspendOnFailure)
	assert.Equal(t, `runner-1/acquisition-key="abc-123"`, job.SuspendOptions.EnvironmentKey)
}

func TestSuspendOptionsDeserialization_Absent(t *testing.T) {
	jsonPayload := `{"id": 10, "token": "test-token"}`

	var job spec.Job
	err := json.Unmarshal([]byte(jsonPayload), &job)
	require.NoError(t, err)

	assert.False(t, job.SuspendOptions.SuspendOnSuccess)
	assert.False(t, job.SuspendOptions.SuspendOnFailure)
	assert.Empty(t, job.SuspendOptions.EnvironmentKey)
}
