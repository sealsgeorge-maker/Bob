package server

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"gitlab.com/gitlab-org/step-runner/pkg/api/service"
	"gitlab.com/gitlab-org/step-runner/pkg/di"
	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
	"gitlab.com/gitlab-org/step-runner/proto"
)

// TestStepRunnerServer is a test helper that wraps a StepRunnerService with an in-process gRPC server.
type TestStepRunnerServer struct {
	*service.StepRunnerService
	t        *testing.T
	server   *grpc.Server
	port     string
	executor func(delegate func())
}

func New(t *testing.T, options ...func(*TestStepRunnerServer)) *TestStepRunnerServer {
	port := bldr.TCPPort(t).FindFree()

	server := &TestStepRunnerServer{
		t:        t,
		server:   nil,
		port:     port,
		executor: func(delegate func()) { delegate() }, // sync executor (does not start a goroutine)
	}

	for _, opt := range options {
		opt(server)
	}

	t.Cleanup(server.Stop)
	return server
}

func (s *TestStepRunnerServer) Serve() *TestStepRunnerServer {
	svcOptions := []func(*service.StepRunnerService){
		service.WithExecutor(s.executor),
	}

	diContainer := di.NewContainer()
	stepParser, err := diContainer.StepParser()
	require.NoError(s.t, err)

	s.StepRunnerService = service.New(stepParser, runner.NewEmptyEnvironment(), svcOptions...)
	s.server = grpc.NewServer(service.ErrorOnPanic()...)
	proto.RegisterStepRunnerServer(s.server, s.StepRunnerService)

	listener, _ := bldr.TCPPort(s.t).Listen(s.port)

	go func() {
		err := s.server.Serve(listener)
		require.NoError(s.t, err)
	}()

	return s
}

func (s *TestStepRunnerServer) NewConnection() *grpc.ClientConn {
	conn, err := grpc.NewClient("localhost:"+s.port, grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(s.t, err)

	s.t.Cleanup(func() { _ = conn.Close() })

	return conn
}

func (s *TestStepRunnerServer) Stop() {
	if s.server != nil {
		s.server.Stop()
		s.server = nil
	}
}

func WithExecutor(executor func(delegate func())) func(*TestStepRunnerServer) {
	return func(server *TestStepRunnerServer) {
		server.executor = executor
	}
}
