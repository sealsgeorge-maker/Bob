//go:build !integration

package plugin

import (
	"context"
	"io"
	"log/slog"
	"github.com/stretchr/testify/mock"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

type MockExecutorPlugin struct {
	mock.Mock
}

func (m *MockExecutorPlugin) SchemaSpec(ctx context.Context) (*common.RunnerConfig, WorkloadOptions, error) {
	args := m.Called(ctx)
	return args.Get(0).(*common.RunnerConfig), args.Get(1).(WorkloadOptions), args.Error(2)
}

func (m *MockExecutorPlugin) Init(ctx context.Context, log *slog.Logger, config common.RunnerConfig) error {
	args := m.Called(ctx, config)
	return args.Error(0)
}

func (m *MockExecutorPlugin) Discover(ctx context.Context, cursor uint64, follow bool, fn func(Credentials, uint64) error) error {
	args := m.Called(ctx, cursor, follow, fn)
	return args.Error(0)
}

func (m *MockExecutorPlugin) WorkloadOptions(ctx context.Context, meta Spec) (WorkloadOptions, error) {
	args := m.Called(ctx, meta)
	return args.Get(0).(WorkloadOptions), args.Error(1)
}

func (m *MockExecutorPlugin) Create(ctx context.Context, credentials Credentials, reservation string, w io.Writer, options WorkloadOptions) error {
	args := m.Called(ctx, credentials, reservation, w, options)
	return args.Error(0)
}

func (m *MockExecutorPlugin) Delete(ctx context.Context, credentials Credentials) error {
	args := m.Called(ctx, credentials)
	return args.Error(0)
}

func (m *MockExecutorPlugin) Connect(ctx context.Context, credentials Credentials) (ExecutionStream, error) {
	args := m.Called(ctx, credentials)
	return args.Get(0).(ExecutionStream), args.Error(1)
}

func (m *MockExecutorPlugin) Reserve(ctx context.Context) (string, error) {
	args := m.Called(ctx)
	return args.String(0), args.Error(1)
}

func (m *MockExecutorPlugin) Unreserve(ctx context.Context, reservation string) error {
	args := m.Called(ctx, reservation)
	return args.Error(0)
}