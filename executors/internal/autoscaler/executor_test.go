//go:build !integration

package autoscaler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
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

// suspendableMockExecutor is a test fixture that implements both common.Executor
// (via the embedded *common.MockExecutor) and common.SuspendableExecutor. It lets
// tests get past validateSuspension's executor-capability check without exercising
// real Suspend/Resume logic.
type suspendableMockExecutor struct {
	*common.MockExecutor
}

func (s *suspendableMockExecutor) Suspend(_ context.Context) (url.Values, error) {
	return nil, nil
}

func (s *suspendableMockExecutor) Resume(_ context.Context, _ url.Values) error {
	return nil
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
		Executor: &suspendableMockExecutor{MockExecutor: common.NewMockExecutor(t)},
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
		Executor: &suspendableMockExecutor{MockExecutor: common.NewMockExecutor(t)},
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

	// MockExecutor satisfies common.Executor but NOT common.SuspendableExecutor,
	// modelling a Docker-like inner executor.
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

	e := &executor{
		Executor: &suspendableMockExecutor{MockExecutor: common.NewMockExecutor(t)},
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

// suspendableMockExecutorWithErr lets a test pin Suspend's return values.
// We don't use a generic mock here because Suspend on the inner executor is
// invoked through a type assertion in handleSuspend, and the auto-generated
// MockSuspendableExecutor doesn't compose with MockExecutor without extra
// glue. This struct keeps the harness aligned with suspendableMockExecutor.
type suspendableMockExecutorWithErr struct {
	*common.MockExecutor
	suspendFields url.Values
	suspendErr    error
}

func (s *suspendableMockExecutorWithErr) Suspend(_ context.Context) (url.Values, error) {
	return s.suspendFields, s.suspendErr
}

func (s *suspendableMockExecutorWithErr) Resume(_ context.Context, _ url.Values) error {
	return nil
}

// TestHandleSuspend_ExecutorErrorSkipsProviderSuspend verifies that when the
// inner executor's Suspend returns an error, handleSuspend does NOT call
// provider.Suspend (which would mark the slot suspended in the taskscaler and
// leak the cloud instance). Asserted indirectly: the mock taskscaler has no
// Suspend/Release expectation, so if provider.Suspend were invoked the test
// would fail with an unexpected call. We also verify a WARNING line is
// written to the build trace.
func TestHandleSuspend_ExecutorErrorSkipsProviderSuspend(t *testing.T) {
	const runnerToken = "handle-suspend-err"
	const runnerID = int64(101)
	const systemID = "sys-1"

	ts := mocks.NewTaskscaler(t)
	// Deliberately no ts.EXPECT().Suspend(...): if provider.Suspend fires,
	// taskscaler.Suspend is reached and the mock fails the test.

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

	acqKey := "acq-key-handle-err"
	acq := mocks.NewAcquisition(t)
	ref := &acquisitionRef{key: acqKey, acq: acq}

	trace := common.NewMockJobTrace(t)
	// Expect a WARNING about the failed suspend to be written to the trace.
	trace.EXPECT().Write(mock.MatchedBy(func(b []byte) bool {
		s := string(b)
		return strings.Contains(s, "WARNING") &&
			strings.Contains(s, "boom") &&
			strings.Contains(s, "environment will be released")
	})).Return(0, nil).Once()

	build := createTestBuild(true, spec.SuspendOptions{SuspendOnSuccess: true})
	build.Runner.Token = runnerToken
	build.Runner.ID = runnerID
	build.Runner.SystemID = systemID
	build.Trace = trace

	inner := &suspendableMockExecutorWithErr{
		MockExecutor: common.NewMockExecutor(t),
		suspendErr:   fmt.Errorf("boom"),
	}

	e := &executor{
		Executor: inner,
		provider: p,
		build:    build,
		config:   *runnerCfg,
	}

	e.handleSuspend(ref)
}

// TestHandleSuspend_ExecutorMissingSuspendableInterface verifies that when
// the inner executor does not implement common.SuspendableExecutor,
// handleSuspend bails out without calling provider.Suspend. validateSuspension
// at Prepare time should have already rejected such a job: this is a
// defensive check.
func TestHandleSuspend_ExecutorMissingSuspendableInterface(t *testing.T) {
	const runnerToken = "handle-suspend-noiface"

	ts := mocks.NewTaskscaler(t)
	// No ts.EXPECT().Suspend: must not be invoked.

	ep := common.NewMockExecutorProvider(t)
	p := New(ep, Config{}).(*provider)
	p.taskscalerNew = mockTaskscalerNew(ts, false)
	p.fleetingRunPlugin = mockFleetingRunPlugin(false)
	p.scalers = map[string]scaler{
		runnerToken: {internal: ts, shutdown: func(_ context.Context) {}},
	}

	runnerCfg := &common.RunnerConfig{}
	runnerCfg.Token = runnerToken

	acq := mocks.NewAcquisition(t)
	ref := &acquisitionRef{key: "acq-key-noiface", acq: acq}

	trace := common.NewMockJobTrace(t)
	// No trace.EXPECT().Write: handleSuspend logs to build.Log() in this
	// path, not to the trace.

	build := createTestBuild(true, spec.SuspendOptions{SuspendOnSuccess: true})
	build.Runner.Token = runnerToken
	build.Trace = trace

	// MockExecutor implements common.Executor but NOT SuspendableExecutor.
	e := &executor{
		Executor: common.NewMockExecutor(t),
		provider: p,
		build:    build,
		config:   *runnerCfg,
	}

	e.handleSuspend(ref)
}

// TestHandleSuspend_HappyPath verifies that on a successful inner Suspend,
// handleSuspend forwards the executor's fields into provider.Suspend, which
// in turn calls scaler.Suspend with the acquisition key and trace.Suspend
// with an environment key carrying those fields.
func TestHandleSuspend_HappyPath(t *testing.T) {
	const runnerToken = "handle-suspend-ok"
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

	acqKey := "acq-key-handle-ok"
	acq := mocks.NewAcquisition(t)
	ref := &acquisitionRef{key: acqKey, acq: acq}

	executorFields := url.Values{"foo": []string{"bar"}}

	ts.EXPECT().Suspend(acqKey).Return(nil).Once()

	trace := common.NewMockJobTrace(t)
	trace.EXPECT().Suspend(mock.MatchedBy(func(envKey string) bool {
		k, err := common.ParseEnvironmentKey(envKey)
		if err != nil {
			return false
		}
		if k.RunnerID != runnerID || k.Fields.Get("acquisition-key") != acqKey {
			return false
		}
		_, executorRT, err := parseAutoscalerEnvironmentKeyFields(k.Fields)
		if err != nil {
			return false
		}
		return assert.ObjectsAreEqual(executorFields, executorRT)
	})).Return(nil).Once()

	build := createTestBuild(true, spec.SuspendOptions{SuspendOnSuccess: true})
	build.Runner.Token = runnerToken
	build.Runner.ID = runnerID
	build.Runner.SystemID = systemID
	build.Trace = trace

	inner := &suspendableMockExecutorWithErr{
		MockExecutor:  common.NewMockExecutor(t),
		suspendFields: executorFields,
	}

	e := &executor{
		Executor: inner,
		provider: p,
		build:    build,
		config:   *runnerCfg,
	}

	e.handleSuspend(ref)
}

// TestFinish_FullSuspendOrchestration drives the full
// Finish -> handleSuspend -> executor.Suspend -> provider.Suspend ->
// scaler.Suspend + trace.Suspend chain through the public Finish API. It
// verifies the inner executor's Finish is still invoked, that the inner
// SuspendableExecutor.Suspend's returned fields flow into the persisted
// environment key, that the taskscaler is suspended (not released), and
// that the trace receives the full env-key string with merged fields.
func TestFinish_FullSuspendOrchestration(t *testing.T) {
	const runnerToken = "finish-orchestration"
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

	acqKey := "finish-orch-acq-key"
	acq := mocks.NewAcquisition(t)
	ref := &acquisitionRef{key: acqKey, acq: acq}

	executorFields := url.Values{"foo": []string{"bar"}}

	// taskscaler.Suspend must be called once with the acquisition key. Release
	// must NOT be called on the happy path: the env was successfully suspended.
	ts.EXPECT().Suspend(acqKey).Return(nil).Once()

	// trace.Suspend receives the full env-key string carrying the runner ID,
	// system ID, the provider-owned acquisition-key field, and the inner
	// executor's "foo=bar" field.
	expectedEnvKey := common.EnvironmentKey{
		RunnerID: runnerID,
		SystemID: systemID,
		Fields: url.Values{
			"acquisition-key": []string{acqKey},
			"foo":             []string{"bar"},
		},
	}.String()
	trace := common.NewMockJobTrace(t)
	trace.EXPECT().Suspend(expectedEnvKey).Return(nil).Once()

	build := createTestBuild(true, spec.SuspendOptions{SuspendOnFailure: true})
	build.Runner.Token = runnerToken
	build.Runner.ID = runnerID
	build.Runner.SystemID = systemID
	build.Trace = trace
	build.ExecutorData = ref
	// Drive Finish through the suspend path: shouldSuspend requires a Failed
	// (or Success) state, and SuspendOnFailure is true above.
	build.SetCurrentState(common.BuildRunRuntimeFailed)

	innerMock := common.NewMockExecutor(t)
	finishErr := fmt.Errorf("script failure")
	// The autoscaler's Finish must delegate to the inner executor's Finish
	// after the suspend chain completes.
	innerMock.On("Finish", finishErr).Return().Once()

	inner := &suspendableMockExecutorWithErr{
		MockExecutor:  innerMock,
		suspendFields: executorFields,
	}

	e := &executor{
		Executor: inner,
		provider: p,
		build:    build,
		config:   *runnerCfg,
	}

	e.Finish(finishErr)
}

func TestGetEnvironmentKeyEmptyValue(t *testing.T) {
	build := createTestBuild(true, spec.SuspendOptions{
		EnvironmentKey: "",
	})
	assert.Empty(t, getEnvironmentKey(build))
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

	// Expect trace.Suspend to be called with an environment key containing the runner ID and acquisition key
	trace.EXPECT().Suspend(mock.MatchedBy(func(envKey string) bool {
		k, err := common.ParseEnvironmentKey(envKey)
		if err != nil {
			return false
		}
		return k.RunnerID == runnerID && k.Fields.Get("acquisition-key") == acqKey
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

func TestProviderSuspend_WithExecutorFields(t *testing.T) {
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

	acqKey := "acq-key-executor-fields"
	ref := &acquisitionRef{
		key: acqKey,
	}

	trace := common.NewMockJobTrace(t)

	ts.EXPECT().Suspend(acqKey).Return(nil).Once()

	executorFields := url.Values{"executor-field": []string{"executor-value"}}

	trace.EXPECT().Suspend(mock.MatchedBy(func(envKey string) bool {
		k, err := common.ParseEnvironmentKey(envKey)
		if err != nil {
			return false
		}
		if k.RunnerID != runnerID || k.Fields.Get("acquisition-key") != acqKey {
			return false
		}
		// Executor-owned fields must round-trip without the autoscaler test
		// naming any inner-executor wire keys.
		_, roundTrippedExecutorFields, err := parseAutoscalerEnvironmentKeyFields(k.Fields)
		if err != nil {
			return false
		}
		return assert.ObjectsAreEqual(executorFields, roundTrippedExecutorFields)
	})).Return(nil).Once()

	p.Suspend(runnerCfg, ref, trace, executorFields)
}

// TestProviderSuspend_DoesNotMutateExecutorFields verifies that the executor's
// returned url.Values is not mutated by the merge in provider.Suspend.
func TestProviderSuspend_DoesNotMutateExecutorFields(t *testing.T) {
	const runnerToken = "suspend-no-mutate"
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

	ref := &acquisitionRef{key: "acq-key-no-mutate"}
	trace := common.NewMockJobTrace(t)

	ts.EXPECT().Suspend(ref.key).Return(nil).Once()
	trace.EXPECT().Suspend(mock.Anything).Return(nil).Once()

	executorFields := url.Values{"executor-field": []string{"v"}}
	p.Suspend(runnerCfg, ref, trace, executorFields)

	assert.NotContains(t, executorFields, "acquisition-key", "executor's map must not gain provider-owned key")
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
		key: acqKey,
		acq: acq,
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
		key: acqKey,
		acq: acq,
	}

	ts.EXPECT().Suspend(acqKey).Return(nil).Once()
	trace.EXPECT().Suspend(mock.MatchedBy(func(envKey string) bool {
		k, err := common.ParseEnvironmentKey(envKey)
		if err != nil {
			return false
		}
		return k.RunnerID == runnerID && k.Fields.Get("acquisition-key") == acqKey
	})).Return(nil).Once()

	p.Suspend(runnerCfg, ref, trace, nil)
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

// suspendableMockExecutorWithResumeErr lets a test pin Resume's return error.
// Prepare delegates to the embedded MockExecutor so the test can stage Prepare
// success/failure via the standard mock expectation.
type suspendableMockExecutorWithResumeErr struct {
	*common.MockExecutor
	resumeErr error
}

func (s *suspendableMockExecutorWithResumeErr) Suspend(_ context.Context) (url.Values, error) {
	return nil, nil
}

func (s *suspendableMockExecutorWithResumeErr) Resume(_ context.Context, _ url.Values) error {
	return s.resumeErr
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
	me := common.NewMockExecutor(t)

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
	me.On("Prepare", mock.Anything).Return(prepareErr).Once()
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
	me := common.NewMockExecutor(t)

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
	me.On("Prepare", mock.Anything).Return(nil).Once()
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

	inner := &suspendableMockExecutorWithResumeErr{
		MockExecutor: me,
		resumeErr:    resumeErr,
	}

	e := &executor{
		Executor: inner,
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
	me := common.NewMockExecutor(t)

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
	me.On("Prepare", mock.Anything).Return(prepareErr).Once()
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
