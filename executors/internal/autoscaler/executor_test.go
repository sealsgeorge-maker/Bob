//go:build !integration

package autoscaler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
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

// mockSuspendableExecutor composes a *common.MockExecutor with a
// *common.MockSuspendableExecutor so that the wrapped value satisfies
// common.SuspendableExecutor and tests can drive Suspend/Resume via testify
// expectations on the embedded MockSuspendableExecutor.
type mockSuspendableExecutor struct {
	*common.MockExecutor
	*common.MockSuspendableExecutor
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

func TestGetEnvironmentKey(t *testing.T) {
	t.Run("FF off", func(t *testing.T) {
		build := createTestBuild(false, spec.SuspendOptions{
			EnvironmentKey: "1/sys-1/acquisition-key=abc",
		})
		assert.Empty(t, getEnvironmentKey(build))
	})

	t.Run("FF on with key", func(t *testing.T) {
		build := createTestBuild(true, spec.SuspendOptions{
			EnvironmentKey: "1/sys-1/acquisition-key=abc",
		})
		assert.Equal(t, "1/sys-1/acquisition-key=abc", getEnvironmentKey(build))
	})

	t.Run("FF on without key", func(t *testing.T) {
		build := createTestBuild(true, spec.SuspendOptions{})
		assert.Empty(t, getEnvironmentKey(build))
	})
}

func TestShouldSkipStage_GetSourcesWhenResuming(t *testing.T) {
	build := createTestBuild(true, spec.SuspendOptions{
		EnvironmentKey: "1/sys-1/acquisition-key=abc",
	})
	e := &executor{build: build}
	skip, reason := e.ShouldSkipStage(common.BuildStageGetSources)
	assert.True(t, skip)
	assert.Equal(t, "resuming suspended environment", reason)
}

func TestShouldSkipStage_NotGetSources(t *testing.T) {
	build := createTestBuild(true, spec.SuspendOptions{
		EnvironmentKey: "1/sys-1/acquisition-key=abc",
	})
	e := &executor{build: build}
	for _, stage := range []common.BuildStage{common.BuildStagePrepare, common.BuildStageDownloadArtifacts} {
		skip, reason := e.ShouldSkipStage(stage)
		assert.False(t, skip)
		assert.Equal(t, "", reason)
	}
}

func TestShouldSkipStage_NoEnvironmentKey(t *testing.T) {
	build := createTestBuild(true, spec.SuspendOptions{})
	e := &executor{build: build}
	skip, reason := e.ShouldSkipStage(common.BuildStageGetSources)
	assert.False(t, skip)
	assert.Equal(t, "", reason)
}

func TestShouldSkipStage_FeatureFlagOff(t *testing.T) {
	build := createTestBuild(false, spec.SuspendOptions{
		EnvironmentKey: "1/sys-1/acquisition-key=abc",
	})
	e := &executor{build: build}
	skip, reason := e.ShouldSkipStage(common.BuildStageGetSources)
	assert.False(t, skip)
	assert.Equal(t, "", reason)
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

	// The composed inner satisfies SuspendableExecutor so the test reaches
	// the downstream nil-scaler check.
	e := &executor{
		Executor: &mockSuspendableExecutor{
			MockExecutor:            common.NewMockExecutor(t),
			MockSuspendableExecutor: common.NewMockSuspendableExecutor(t),
		},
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

	// The composed inner satisfies SuspendableExecutor so the test reaches
	// the downstream HasCapability check on the scaler.
	e := &executor{
		Executor: &mockSuspendableExecutor{
			MockExecutor:            common.NewMockExecutor(t),
			MockSuspendableExecutor: common.NewMockSuspendableExecutor(t),
		},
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

func TestValidateSuspension_NonSuspendableExecutor(t *testing.T) {
	const runnerToken = "test-token-nonsusp"

	runnerCfg := &common.RunnerConfig{}
	runnerCfg.Token = runnerToken

	ep := common.NewMockExecutorProvider(t)
	p := New(ep, Config{}).(*provider)
	p.taskscalerNew = mockTaskscalerNew(nil, false)
	p.fleetingRunPlugin = mockFleetingRunPlugin(false)
	// scalers map deliberately empty: the new SuspendableExecutor check must
	// fire BEFORE the scaler-nil check, so the test should not depend on the
	// scaler being initialized.
	p.scalers = map[string]scaler{}

	build := createTestBuild(true, spec.SuspendOptions{
		SuspendOnFailure: true,
	})
	build.Runner.Token = runnerToken

	// A bare common.MockExecutor does NOT implement common.SuspendableExecutor,
	// so the validateSuspension check on the inner executor's capability fails.
	e := &executor{
		Executor: common.NewMockExecutor(t),
		provider: p,
		build:    build,
		config:   *runnerCfg,
	}

	err := e.validateSuspension(common.ExecutorPrepareOptions{
		Config: runnerCfg,
		Build:  build,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "inner executor does not support it")
}

func TestValidateSuspension_SuspendableExecutorPasses(t *testing.T) {
	const runnerToken = "test-token-susp-pass"

	runnerCfg := &common.RunnerConfig{}
	runnerCfg.Token = runnerToken

	ts := mocks.NewTaskscaler(t)
	ts.EXPECT().HasCapability(mock.Anything).Return(true).Once()

	ep := common.NewMockExecutorProvider(t)
	p := New(ep, Config{}).(*provider)
	p.taskscalerNew = mockTaskscalerNew(ts, false)
	p.fleetingRunPlugin = mockFleetingRunPlugin(false)
	p.scalers = map[string]scaler{
		runnerToken: {internal: ts, shutdown: func(_ context.Context) {}},
	}

	build := createTestBuild(true, spec.SuspendOptions{
		SuspendOnFailure: true,
	})
	build.Runner.Token = runnerToken

	// The composed mockSuspendableExecutor satisfies common.SuspendableExecutor,
	// so validateSuspension's type assertion succeeds.
	e := &executor{
		Executor: &mockSuspendableExecutor{
			MockExecutor:            common.NewMockExecutor(t),
			MockSuspendableExecutor: common.NewMockSuspendableExecutor(t),
		},
		provider: p,
		build:    build,
		config:   *runnerCfg,
	}

	err := e.validateSuspension(common.ExecutorPrepareOptions{
		Config: runnerCfg,
		Build:  build,
	})
	assert.NoError(t, err)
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

// TestExecutor_Suspend_HappyPath verifies that on a successful inner Suspend
// followed by a successful taskscaler.Suspend, the wrapper's Suspend returns
// fields that combine the inner executor's fields with the autoscaler's
// acquisition-key.
func TestExecutor_Suspend_HappyPath(t *testing.T) {
	const runnerToken = "exec-suspend-ok"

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

	acqKey := "acq-key-exec-suspend-ok"
	acq := mocks.NewAcquisition(t)
	ref := &acquisitionRef{key: acqKey, acq: acq}

	ts.EXPECT().Suspend(acqKey).Return(nil).Once()

	build := createTestBuild(true, spec.SuspendOptions{SuspendOnSuccess: true})
	build.Runner.Token = runnerToken
	build.ExecutorData = ref

	inner := &mockSuspendableExecutor{
		MockExecutor:            common.NewMockExecutor(t),
		MockSuspendableExecutor: common.NewMockSuspendableExecutor(t),
	}
	inner.MockSuspendableExecutor.On("Suspend", mock.Anything).
		Return(url.Values{"foo": []string{"bar"}}, nil).Once()

	e := &executor{
		Executor: inner,
		provider: p,
		build:    build,
		config:   *runnerCfg,
	}

	fields, err := e.Suspend(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "bar", fields.Get("foo"))
	assert.Equal(t, acqKey, fields.Get("acquisition-key"))
}

// TestExecutor_Suspend_InnerError verifies that when the inner executor's
// Suspend returns an error, the wrapper's Suspend wraps it and does NOT
// reach taskscaler.Suspend (which would leak the slot's cloud instance).
func TestExecutor_Suspend_InnerError(t *testing.T) {
	const runnerToken = "exec-suspend-inner-err"

	ts := mocks.NewTaskscaler(t)
	// Deliberately no ts.EXPECT().Suspend: a call would fail the test.

	ep := common.NewMockExecutorProvider(t)
	p := New(ep, Config{}).(*provider)
	p.taskscalerNew = mockTaskscalerNew(ts, false)
	p.fleetingRunPlugin = mockFleetingRunPlugin(false)
	p.scalers = map[string]scaler{
		runnerToken: {internal: ts, shutdown: func(_ context.Context) {}},
	}

	runnerCfg := &common.RunnerConfig{}
	runnerCfg.Token = runnerToken

	acqKey := "acq-key-inner-err"
	acq := mocks.NewAcquisition(t)
	ref := &acquisitionRef{key: acqKey, acq: acq}

	build := createTestBuild(true, spec.SuspendOptions{SuspendOnSuccess: true})
	build.Runner.Token = runnerToken
	build.ExecutorData = ref

	inner := &mockSuspendableExecutor{
		MockExecutor:            common.NewMockExecutor(t),
		MockSuspendableExecutor: common.NewMockSuspendableExecutor(t),
	}
	inner.MockSuspendableExecutor.On("Suspend", mock.Anything).Return(nil, fmt.Errorf("boom")).Once()

	e := &executor{
		Executor: inner,
		provider: p,
		build:    build,
		config:   *runnerCfg,
	}

	fields, err := e.Suspend(t.Context())
	require.Error(t, err)
	assert.Nil(t, fields)
	assert.Contains(t, err.Error(), "inner executor suspend")
}

// TestExecutor_Suspend_TaskscalerError verifies that when taskscaler.Suspend
// fails after a successful inner Suspend, the wrapper falls back to
// scaler.Release so the cloud instance is reclaimed, and returns an error
// wrapping "marking slot suspended".
func TestExecutor_Suspend_TaskscalerError(t *testing.T) {
	const runnerToken = "exec-suspend-ts-err"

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

	acqKey := "acq-key-ts-err"
	acq := mocks.NewAcquisition(t)
	ref := &acquisitionRef{key: acqKey, acq: acq}

	ts.EXPECT().Suspend(acqKey).Return(fmt.Errorf("ts boom")).Once()
	ts.EXPECT().Release(acqKey).Return().Once()

	build := createTestBuild(true, spec.SuspendOptions{SuspendOnSuccess: true})
	build.Runner.Token = runnerToken
	build.ExecutorData = ref

	inner := &mockSuspendableExecutor{
		MockExecutor:            common.NewMockExecutor(t),
		MockSuspendableExecutor: common.NewMockSuspendableExecutor(t),
	}
	inner.MockSuspendableExecutor.On("Suspend", mock.Anything).Return(url.Values{}, nil).Once()

	e := &executor{
		Executor: inner,
		provider: p,
		build:    build,
		config:   *runnerCfg,
	}

	fields, err := e.Suspend(t.Context())
	require.Error(t, err)
	assert.Nil(t, fields)
	assert.Contains(t, err.Error(), "marking slot suspended")
}

// TestExecutor_Suspend_NoTaskscaler verifies that when the runner has no
// taskscaler initialized, the wrapper's Suspend returns an explicit error.
func TestExecutor_Suspend_NoTaskscaler(t *testing.T) {
	const runnerToken = "exec-suspend-no-ts"

	ep := common.NewMockExecutorProvider(t)
	p := New(ep, Config{}).(*provider)
	p.taskscalerNew = mockTaskscalerNew(nil, false)
	p.fleetingRunPlugin = mockFleetingRunPlugin(false)
	// scalers map is empty: getRunnerTaskscaler returns nil.
	p.scalers = map[string]scaler{}

	runnerCfg := &common.RunnerConfig{}
	runnerCfg.Token = runnerToken

	acqKey := "acq-key-no-ts"
	acq := mocks.NewAcquisition(t)
	ref := &acquisitionRef{key: acqKey, acq: acq}

	build := createTestBuild(true, spec.SuspendOptions{SuspendOnSuccess: true})
	build.Runner.Token = runnerToken
	build.ExecutorData = ref

	inner := &mockSuspendableExecutor{
		MockExecutor:            common.NewMockExecutor(t),
		MockSuspendableExecutor: common.NewMockSuspendableExecutor(t),
	}
	inner.MockSuspendableExecutor.On("Suspend", mock.Anything).Return(url.Values{}, nil).Once()

	e := &executor{
		Executor: inner,
		provider: p,
		build:    build,
		config:   *runnerCfg,
	}

	fields, err := e.Suspend(t.Context())
	require.Error(t, err)
	assert.Nil(t, fields)
	assert.Contains(t, err.Error(), "taskscaler not initialized")
}

// TestExecutor_Resume_DelegatesToInner verifies that the wrapper's Resume
// delegates to an inner executor that implements SuspendableExecutor.
func TestExecutor_Resume_DelegatesToInner(t *testing.T) {
	inner := &mockSuspendableExecutor{
		MockExecutor:            common.NewMockExecutor(t),
		MockSuspendableExecutor: common.NewMockSuspendableExecutor(t),
	}
	inner.MockSuspendableExecutor.On("Resume", mock.Anything, mock.Anything).Return(nil).Once()

	e := &executor{
		Executor: inner,
		build:    &common.Build{},
	}

	err := e.Resume(t.Context(), url.Values{"foo": []string{"bar"}})
	require.NoError(t, err)
}

func TestGetEnvironmentKeyEmptyValue(t *testing.T) {
	build := createTestBuild(true, spec.SuspendOptions{
		EnvironmentKey: "",
	})
	assert.Empty(t, getEnvironmentKey(build))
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
// scaler.Release (not suspend) when no suspension was requested.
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

	build := createTestBuild(true, spec.SuspendOptions{
		SuspendOnSuccess: true,
	})
	build.Runner.Token = runnerToken

	acq := mocks.NewAcquisition(t)
	ref := &acquisitionRef{
		key: acqKey,
		acq: acq,
	}

	// Release() now always calls scaler.Release when acq is set
	ts.EXPECT().Release(acqKey).Return().Once()

	p.Release(runnerCfg, ref)
}

func TestPrepareResume_UnreservesNewKey(t *testing.T) {
	const (
		runnerToken  = "test-token-resume"
		runnerID     = int64(101)
		systemID     = "sys-1"
		newKey       = "test-token-new-key-123"
		suspendedKey = "test-token-suspended-key-456"
		envKeyValue  = "101/sys-1/acquisition-key=test-token-suspended-key-456"
	)

	ts := mocks.NewTaskscaler(t)
	ep := common.NewMockExecutorProvider(t)
	me := &mockSuspendableExecutor{
		MockExecutor:            common.NewMockExecutor(t),
		MockSuspendableExecutor: common.NewMockSuspendableExecutor(t),
	}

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
	me.MockExecutor.On("Prepare", mock.Anything).Return(nil).Once()
	// The composed inner satisfies SuspendableExecutor, so prepareResume calls
	// Resume on the inner executor after a successful inner Prepare.
	me.MockSuspendableExecutor.On("Resume", mock.Anything, mock.Anything).Return(nil).Once()

	build := createTestBuild(true, spec.SuspendOptions{
		EnvironmentKey: envKeyValue,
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

// TestPrepareResume_InnerPrepareFails_ReSuspends verifies that when the inner
// Executor.Prepare fails after scaler.Resume already succeeded, prepareResume
// re-marks the acquisition suspended (preserving the env-key contract) instead
// of releasing it. The original Prepare error is returned to the caller.
func TestPrepareResume_InnerPrepareFails_ReSuspends(t *testing.T) {
	const (
		runnerToken  = "test-token-resume-prep-fail"
		runnerID     = int64(101)
		systemID     = "sys-1"
		newKey       = "new-key-prep-fail"
		suspendedKey = "suspended-key-prep-fail"
		envKeyValue  = "101/sys-1/acquisition-key=suspended-key-prep-fail"
	)

	prepareErr := fmt.Errorf("inner prepare boom")

	ts := mocks.NewTaskscaler(t)
	ep := common.NewMockExecutorProvider(t)
	me := &mockSuspendableExecutor{
		MockExecutor:            common.NewMockExecutor(t),
		MockSuspendableExecutor: common.NewMockSuspendableExecutor(t),
	}

	p := New(ep, Config{}).(*provider)
	p.taskscalerNew = mockTaskscalerNew(ts, false)
	p.fleetingRunPlugin = mockFleetingRunPlugin(false)
	p.scalers = map[string]scaler{
		runnerToken: {internal: ts, shutdown: func(_ context.Context) {}},
	}

	mockAcq := mocks.NewAcquisition(t)
	mockAcq.EXPECT().InstanceID().Return("i-prep-fail").Maybe()
	ts.EXPECT().Unreserve(newKey).Once()
	ts.EXPECT().HasCapability(mock.Anything).Return(true).Once()
	ts.EXPECT().Resume(mock.Anything, suspendedKey).Return(mockAcq, nil).Once()
	me.MockExecutor.On("Prepare", mock.Anything).Return(prepareErr).Once()
	// Critical: re-suspend, NOT release.
	ts.EXPECT().Suspend(suspendedKey).Return(nil).Once()

	build := createTestBuild(true, spec.SuspendOptions{
		EnvironmentKey: envKeyValue,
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
	require.ErrorIs(t, err, prepareErr)
	var be *common.BuildError
	require.ErrorAs(t, err, &be)
	assert.Equal(t, common.RunnerSystemFailure, be.FailureReason)
}

// TestPrepareResume_ExecutorResumeFails_ReSuspends verifies that when the inner
// SuspendableExecutor.Resume fails after both scaler.Resume and the inner
// Executor.Prepare have succeeded, prepareResume re-marks the acquisition
// suspended and returns the wrapped resume error.
func TestPrepareResume_ExecutorResumeFails_ReSuspends(t *testing.T) {
	const (
		runnerToken  = "test-token-resume-resume-fail"
		runnerID     = int64(101)
		systemID     = "sys-1"
		newKey       = "new-key-resume-fail"
		suspendedKey = "suspended-key-resume-fail"
		envKeyValue  = "101/sys-1/acquisition-key=suspended-key-resume-fail"
	)

	resumeErr := fmt.Errorf("inner resume boom")

	ts := mocks.NewTaskscaler(t)
	ep := common.NewMockExecutorProvider(t)
	me := &mockSuspendableExecutor{
		MockExecutor:            common.NewMockExecutor(t),
		MockSuspendableExecutor: common.NewMockSuspendableExecutor(t),
	}

	p := New(ep, Config{}).(*provider)
	p.taskscalerNew = mockTaskscalerNew(ts, false)
	p.fleetingRunPlugin = mockFleetingRunPlugin(false)
	p.scalers = map[string]scaler{
		runnerToken: {internal: ts, shutdown: func(_ context.Context) {}},
	}

	mockAcq := mocks.NewAcquisition(t)
	mockAcq.EXPECT().InstanceID().Return("i-resume-fail").Maybe()
	ts.EXPECT().Unreserve(newKey).Once()
	ts.EXPECT().HasCapability(mock.Anything).Return(true).Once()
	ts.EXPECT().Resume(mock.Anything, suspendedKey).Return(mockAcq, nil).Once()
	me.MockExecutor.On("Prepare", mock.Anything).Return(nil).Once()
	me.MockSuspendableExecutor.On("Resume", mock.Anything, mock.Anything).Return(resumeErr).Once()
	// Critical: re-suspend, NOT release.
	ts.EXPECT().Suspend(suspendedKey).Return(nil).Once()

	build := createTestBuild(true, spec.SuspendOptions{
		EnvironmentKey: envKeyValue,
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
	require.Error(t, err)
	assert.ErrorIs(t, err, resumeErr)
	assert.Contains(t, err.Error(), "executor resume failed")
	var be *common.BuildError
	require.ErrorAs(t, err, &be)
	assert.Equal(t, common.RunnerSystemFailure, be.FailureReason)
}

// TestPrepareResume_ReSuspendFails_StillReturnsOriginalError verifies that if
// scaler.Suspend itself fails during the rollback after a failed inner Prepare,
// prepareResume still returns the ORIGINAL Prepare error (not the Suspend
// error). The Suspend failure is logged at Error level: we don't fall back
// to scaler.Release.
func TestPrepareResume_ReSuspendFails_StillReturnsOriginalError(t *testing.T) {
	const (
		runnerToken  = "test-token-resume-rollback-fail"
		runnerID     = int64(101)
		systemID     = "sys-1"
		newKey       = "new-key-rollback-fail"
		suspendedKey = "suspended-key-rollback-fail"
		envKeyValue  = "101/sys-1/acquisition-key=suspended-key-rollback-fail"
	)

	prepareErr := fmt.Errorf("inner prepare boom")
	rollbackErr := fmt.Errorf("rollback suspend boom")

	ts := mocks.NewTaskscaler(t)
	ep := common.NewMockExecutorProvider(t)
	me := &mockSuspendableExecutor{
		MockExecutor:            common.NewMockExecutor(t),
		MockSuspendableExecutor: common.NewMockSuspendableExecutor(t),
	}

	p := New(ep, Config{}).(*provider)
	p.taskscalerNew = mockTaskscalerNew(ts, false)
	p.fleetingRunPlugin = mockFleetingRunPlugin(false)
	p.scalers = map[string]scaler{
		runnerToken: {internal: ts, shutdown: func(_ context.Context) {}},
	}

	mockAcq := mocks.NewAcquisition(t)
	mockAcq.EXPECT().InstanceID().Return("i-rollback-fail").Maybe()
	ts.EXPECT().Unreserve(newKey).Once()
	ts.EXPECT().HasCapability(mock.Anything).Return(true).Once()
	ts.EXPECT().Resume(mock.Anything, suspendedKey).Return(mockAcq, nil).Once()
	me.MockExecutor.On("Prepare", mock.Anything).Return(prepareErr).Once()
	// Rollback Suspend itself fails. Crucially, scaler.Release MUST NOT be
	// called: destructive recovery is worse than the inconsistent state.
	ts.EXPECT().Suspend(suspendedKey).Return(rollbackErr).Once()

	build := createTestBuild(true, spec.SuspendOptions{
		EnvironmentKey: envKeyValue,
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
	// Caller sees the ORIGINAL Prepare error, not the rollback Suspend error.
	require.ErrorIs(t, err, prepareErr)
	assert.NotContains(t, err.Error(), rollbackErr.Error())
	var be *common.BuildError
	require.ErrorAs(t, err, &be)
	assert.Equal(t, common.RunnerSystemFailure, be.FailureReason)
}

func TestSuspendOptionsDeserialization(t *testing.T) {
	jsonPayload := `{
		"id": 10,
		"token": "test-token",
		"suspend_options": {
			"suspend_on_success": true,
			"suspend_on_failure": false,
			"environment_key": "1/sys-1/acquisition-key=abc-123"
		}
	}`

	var job spec.Job
	err := json.Unmarshal([]byte(jsonPayload), &job)
	require.NoError(t, err)

	assert.True(t, job.SuspendOptions.SuspendOnSuccess)
	assert.False(t, job.SuspendOptions.SuspendOnFailure)
	assert.Equal(t, "1/sys-1/acquisition-key=abc-123", job.SuspendOptions.EnvironmentKey)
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
