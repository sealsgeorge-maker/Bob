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

// createTestBuild creates a *common.Build with the SuspendableEnvironments
// feature flag enabled and the given suspend options.
func createTestBuild(opts spec.SuspendOptions) *common.Build {
	build := &common.Build{
		Runner: &common.RunnerConfig{
			RunnerSettings: common.RunnerSettings{
				FeatureFlags: map[string]bool{
					featureflags.SuspendableEnvironments: true,
				},
			},
		},
	}
	build.Job.SuspendOptions = opts
	return build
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

	build := createTestBuild(spec.SuspendOptions{SuspendOnSuccess: true})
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

	build := createTestBuild(spec.SuspendOptions{SuspendOnSuccess: true})
	build.Runner.Token = runnerToken
	build.ExecutorData = ref

	inner := &mockSuspendableExecutor{
		MockExecutor:            common.NewMockExecutor(t),
		MockSuspendableExecutor: common.NewMockSuspendableExecutor(t),
	}
	innerErr := fmt.Errorf("boom")
	inner.MockSuspendableExecutor.On("Suspend", mock.Anything).Return(nil, innerErr).Once()

	e := &executor{
		Executor: inner,
		provider: p,
		build:    build,
		config:   *runnerCfg,
	}

	fields, err := e.Suspend(t.Context())
	require.Error(t, err)
	assert.Nil(t, fields)
	assert.ErrorIs(t, err, innerErr)
}

// TestExecutor_Suspend_TaskscalerError verifies that when taskscaler.Suspend
// fails after a successful inner Suspend, the wrapper propagates the error.
// The framework's deferred provider.Release handles slot reclamation; we
// don't release explicitly here.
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

	tsErr := fmt.Errorf("ts boom")
	ts.EXPECT().Suspend(acqKey).Return(tsErr).Once()

	build := createTestBuild(spec.SuspendOptions{SuspendOnSuccess: true})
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
	assert.ErrorIs(t, err, tsErr)
}

// TestExecutor_Suspend_InnerNotSuspendable verifies that when the inner
// executor does NOT implement SuspendableExecutor, executor.Suspend returns
// an error and does NOT call taskscaler.Suspend (the slot must remain owned
// for the framework's normal cleanup to release).
func TestExecutor_Suspend_InnerNotSuspendable(t *testing.T) {
	const runnerToken = "exec-suspend-not-suspendable"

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

	acqKey := "acq-key-not-suspendable"
	acq := mocks.NewAcquisition(t)
	ref := &acquisitionRef{key: acqKey, acq: acq}

	build := createTestBuild(spec.SuspendOptions{SuspendOnSuccess: true})
	build.Runner.Token = runnerToken
	build.ExecutorData = ref

	// Inner is a plain MockExecutor — does NOT implement SuspendableExecutor.
	inner := common.NewMockExecutor(t)

	e := &executor{
		Executor: inner,
		provider: p,
		build:    build,
		config:   *runnerCfg,
	}

	fields, err := e.Suspend(t.Context())
	require.Error(t, err)
	assert.Nil(t, fields)
	assert.Contains(t, err.Error(), "executor does not support suspend")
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

	build := createTestBuild(spec.SuspendOptions{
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

	build := createTestBuild(spec.SuspendOptions{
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

// TestPrepareResume_InnerPrepareFails_ReturnsError verifies that when the inner
// Executor.Prepare fails, the original error propagates and the slot is left
// for the framework's normal cleanup to release.
func TestPrepareResume_InnerPrepareFails_ReturnsError(t *testing.T) {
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

	build := createTestBuild(spec.SuspendOptions{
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
}

// TestPrepareResume_ExecutorResumeFails_ReturnsError verifies that when the
// inner SuspendableExecutor.Resume fails after scaler.Resume and the inner
// Executor.Prepare have succeeded, prepareResume returns the wrapped resume
// error and leaves the slot for the framework's normal cleanup to release.
func TestPrepareResume_ExecutorResumeFails_ReturnsError(t *testing.T) {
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

	build := createTestBuild(spec.SuspendOptions{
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
}

// TestPrepareResume_ScalerResumeFails verifies that when taskscaler.Resume
// returns an error, prepareResume returns the wrapped error and does NOT call
// inner Prepare or inner Resume.
func TestPrepareResume_ScalerResumeFails(t *testing.T) {
	const (
		runnerToken  = "test-token-scaler-resume-err"
		runnerID     = int64(101)
		systemID     = "sys-1"
		newKey       = "new-key-scaler-resume-err"
		suspendedKey = "suspended-key-resume-err"
		envKeyValue  = "101/sys-1/acquisition-key=suspended-key-resume-err"
	)

	resumeErr := fmt.Errorf("ts resume boom")

	ts := mocks.NewTaskscaler(t)
	ep := common.NewMockExecutorProvider(t)
	// No Prepare expectation on me.MockExecutor and no Resume expectation on
	// the SuspendableExecutor — their absence means a call fails the test.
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

	ts.EXPECT().HasCapability(mock.Anything).Return(true).Once()
	ts.EXPECT().Resume(mock.Anything, suspendedKey).Return(nil, resumeErr).Once()

	build := createTestBuild(spec.SuspendOptions{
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
	assert.Contains(t, err.Error(), "resuming acquisition")
}

// TestPrepareResume_ValidateEnvKeyRejections covers early-exit paths in
// validateEnvKey. When validation fails, prepareResume must return the
// validation error before calling HasCapability or Resume on the scaler.
func TestPrepareResume_ValidateEnvKeyRejections(t *testing.T) {
	const (
		runnerToken = "test-token-validate-env-key"
		runnerID    = int64(101)
		systemID    = "sys-1"
		newKey      = "new-key-validate"
	)

	tests := map[string]struct {
		envKey      string
		wantSubstr  string
	}{
		"wrong runner ID": {
			envKey:     "99/sys-1/acquisition-key=k",
			wantSubstr: "environment key was issued by runner 99, not 101",
		},
		"wrong system ID": {
			envKey:     "101/other-sys/acquisition-key=k",
			wantSubstr: "environment key was issued by machine",
		},
		"missing acquisition-key": {
			envKey:     "101/sys-1/x=y",
			wantSubstr: "acquisition-key is required",
		},
	}

	for tn, tc := range tests {
		t.Run(tn, func(t *testing.T) {
			ts := mocks.NewTaskscaler(t)
			ep := common.NewMockExecutorProvider(t)
			// No HasCapability/Resume expectations: validation must short-circuit.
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

			build := createTestBuild(spec.SuspendOptions{
				EnvironmentKey: tc.envKey,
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
			assert.Contains(t, err.Error(), tc.wantSubstr)
		})
	}
}

// TestPrepareResume_NoSuspendResumeCapability verifies that when the cloud
// plugin lacks the suspend/resume capability, prepareResume returns an error
// and does NOT call Resume on the scaler nor Prepare/Resume on the inner
// executor.
func TestPrepareResume_NoSuspendResumeCapability(t *testing.T) {
	const (
		runnerToken = "test-token-no-capability"
		runnerID    = int64(101)
		systemID    = "sys-1"
		newKey      = "new-key-no-capability"
		envKeyValue = "101/sys-1/acquisition-key=suspended-key-no-capability"
	)

	ts := mocks.NewTaskscaler(t)
	ep := common.NewMockExecutorProvider(t)
	// No Resume expectation on ts; no Prepare/Resume expectation on the inner.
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

	ts.EXPECT().HasCapability(mock.Anything).Return(false).Once()

	build := createTestBuild(spec.SuspendOptions{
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
	assert.Contains(t, err.Error(), "cloud plugin does not support suspend/resume")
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
