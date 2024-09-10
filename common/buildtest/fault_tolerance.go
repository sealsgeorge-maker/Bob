package buildtest

import (
	"context"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/network"
)

const shell = "fault-tolerance-shell"

func init() {
	s := common.MockShell{}
	s.On("GetName").Return(shell)
	s.On("IsDefault").Return(false)
	s.On("GenerateScript", mock.Anything, mock.Anything, mock.Anything).Return("script", nil)
	common.RegisterShell(&s)
}

type testFaultToleranceExecutor struct {
	common.Executor
	common.StatefulExecutor
}

type statefulExecutorState struct {
}

func ptr[T any](v T) *T {
	return &v
}

func setupMocksSuccess(t *testing.T, cfg *common.RunnerConfig) (
	*testFaultToleranceExecutor,
	common.ExecutorProvider,
	common.JobTrace,
	*common.MockJobStore,
	*common.Job,
) {
	response, err := common.GetSuccessfulBuild()
	require.NoError(t, err)

	store := common.NewMockJobStore(t)
	store.On("Request").Return(nil, nil).Once()

	nw := common.NewMockNetwork(t)
	nw.On("RequestJob", mock.Anything, mock.Anything, mock.Anything).Return(&response, true).Once()
	nw.On("UpdateJob", mock.Anything, mock.Anything, mock.Anything).Return(common.UpdateJobResult{
		State: common.UpdateSucceeded,
	}).Maybe()

	var sentOffset int
	var call *mock.Call
	call = nw.On("PatchTrace", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			content := args.Get(2).([]byte)
			sentOffset += len(content)

			call.ReturnArguments = []any{common.PatchTraceResult{
				SentOffset: sentOffset,
				State:      common.PatchSucceeded,
			}}
		})

	manager := common.NewStatefulJobManager(
		nw,
		store,
		network.ClientJobTraceProvider{},
		logrus.New(),
	)

	job, _ := manager.RequestJob(context.Background(), *cfg, nil)

	trace, err := manager.ProcessJob(*cfg, &common.JobCredentials{ID: 1}, 0)
	require.NoError(t, err)

	store.On("Update", job).Return(nil).Maybe()
	store.On("Remove", job).Return(nil).Once()

	e := common.NewMockExecutor(t)

	e.On("Shell").Return(&common.ShellScriptInfo{Shell: shell})
	e.On("Prepare", mock.Anything).Return(nil).Once()
	e.On("Run", mock.Anything).Return(nil)
	e.On("Finish", mock.Anything).Once()
	e.On("Cleanup").Once()

	statefulExecutor := common.NewMockStatefulExecutor(t)

	state := &statefulExecutorState{}

	//statefulExecutor.On("Resume", mock.Anything).Return(nil).Once()
	statefulExecutor.On("GetState").Return(state).Once()
	//statefulExecutor.On("SetState", state).Return(true).Once()

	executor := &testFaultToleranceExecutor{
		Executor:         e,
		StatefulExecutor: statefulExecutor,
	}

	provider := common.NewMockExecutorProvider(t)

	provider.On("CanCreate").Return(true).Once()
	provider.On("Create").Return(executor).Once()
	provider.On("GetDefaultShell").Return("script-shell").Once()
	provider.On("GetFeatures", mock.Anything).Return(nil).Twice()

	common.RegisterExecutorProvider(cfg.Executor, provider)

	return executor, provider, trace, store, job
}

func TestFaultTolerance(t *testing.T) {
	tests := map[string]struct {
		cfg func(t *testing.T) *common.RunnerConfig

		setupMocks func(
			t *testing.T,
			cfg *common.RunnerConfig,
		) (
			*testFaultToleranceExecutor,
			common.ExecutorProvider,
			common.JobTrace,
			*common.MockJobStore,
			*common.Job,
		)
	}{
		"no restarts": {
			cfg: func(t *testing.T) *common.RunnerConfig {
				cfg := &common.RunnerConfig{}
				cfg.Executor = t.Name()
				cfg.Store = &common.StoreConfig{
					Name:           t.Name(),
					HealthInterval: ptr(1),
					HealthTimeout:  ptr(3),
				}

				return cfg
			},

			setupMocks: setupMocksSuccess,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			cfg := tt.cfg(t)

			_, _, trace, store, job := tt.setupMocks(t, cfg)

			build := common.NewBuild(
				job,
				store,
				cfg,
			)

			err := build.Run(&common.Config{}, trace)
			require.NoError(t, err)

			time.Sleep(time.Second)
		})
	}
}
