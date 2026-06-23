package main

import (
	"context"
	"io"
	"log/slog"

	"github.com/hashicorp/go-plugin"

	runnerPlugin "gitlab.com/gitlab-org/gitlab-runner/executors/plugin" 
	"gitlab.com/gitlab-org/gitlab-runner/common"
)

type stubExecutor struct{}

func (s *stubExecutor) SchemaSpec(ctx context.Context) (*common.RunnerConfig, runnerPlugin.WorkloadOptions, error) { return nil, nil, nil }
func (s *stubExecutor) Init(ctx context.Context, log *slog.Logger, config common.RunnerConfig) error          { return nil }
func (s *stubExecutor) Discover(ctx context.Context, cursor uint64, follow bool, fn func(runnerPlugin.Credentials, uint64) error) error { return nil }
func (s *stubExecutor) WorkloadOptions(ctx context.Context, meta runnerPlugin.Spec) (runnerPlugin.WorkloadOptions, error) { return runnerPlugin.WorkloadOptions{}, nil }
func (s *stubExecutor) Delete(ctx context.Context, credentials runnerPlugin.Credentials) error { return nil }
func (s *stubExecutor) Reserve(ctx context.Context) (string, error)                          { return "stub-reservation-123", nil }
func (s *stubExecutor) Unreserve(ctx context.Context, reservation string) error              { return nil }

func (s *stubExecutor) Create(ctx context.Context, credentials runnerPlugin.Credentials, reservation string, w io.Writer, options runnerPlugin.WorkloadOptions) error {
	_, _ = w.Write([]byte("Stub Plugin: Environment created\n"))
	return nil
}

func (s *stubExecutor) Connect(ctx context.Context, credentials runnerPlugin.Credentials) (runnerPlugin.ExecutionStream, error) {
	pr, pw := io.Pipe()
	return &echoConn{reader: pr, writer: pw}, nil
}

type echoConn struct {
	reader *io.PipeReader
	writer *io.PipeWriter
}
func (e *echoConn) Read(p []byte) (n int, err error)  { return e.reader.Read(p) }
func (e *echoConn) Write(p []byte) (n int, err error) { return e.writer.Write(p) }
func (e *echoConn) ExitCode() int                     { return 0 }
func (e *echoConn) Close() error {
	_ = e.writer.Close()
	return e.reader.Close()
}

func main() {
	plugin.Serve(&plugin.ServeConfig{
		HandshakeConfig: runnerPlugin.Handshake,
		Plugins: map[string]plugin.Plugin{
			runnerPlugin.ExecutorPluginName: &runnerPlugin.ExecutorGRPCPlugin{Impl: &stubExecutor{}}, 
		},
		GRPCServer: plugin.DefaultGRPCServer,
	})
}