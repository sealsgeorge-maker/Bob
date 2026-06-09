package integration_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"gitlab.com/gitlab-org/step-runner/pkg/api/client"
	"gitlab.com/gitlab-org/step-runner/pkg/api/client/basic"
	"gitlab.com/gitlab-org/step-runner/pkg/di"
	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
	"gitlab.com/gitlab-org/step-runner/proto"
)

// TestCancelViaGRPC drives the full Cancel stack end-to-end:
// real gRPC server (service.StepRunnerService) -> JobCtrl -> Function -> builtin shutdown,
// against a real compiled YAML step tree. The unit test at
// pkg/api/service/service_test.go::Test_StepRunnerService_Cancel uses a mocked step; this
// test covers the integration path with a real exec step (integration_test/steps/sleep).
func TestCancelViaGRPC(t *testing.T) {
	sleepStepPath := bldr.Project(t).Resource("integration_test/steps/sleep")

	srClient, cleanup := startServerAndClient(t)
	defer cleanup()

	gracefulExit := 2 * time.Second
	jobTimeout := 60 * time.Second
	rr := &client.RunRequest{
		Id:                  bldr.Random(t).String(),
		Timeout:             &jobTimeout,
		GracefulExitTimeout: &gracefulExit,
		Steps: fmt.Sprintf(`spec: {}
---
run:
  - name: sleep
    func: %s
    inputs:
      seconds: 30
`, sleepStepPath),
	}

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	require.NoError(t, srClient.Run(ctx, rr))
	t.Cleanup(func() { _ = srClient.Close(t.Context(), rr.Id) })

	// Wait for the job to actually start running before cancelling.
	require.Eventually(t, func() bool {
		st, err := srClient.Status(ctx, rr.Id)
		return err == nil && st.State == client.StateRunning
	}, 5*time.Second, 50*time.Millisecond, "job never reached running state")

	require.NoError(t, srClient.Cancel(ctx, rr.Id))

	// Cancel is a signal; it must propagate through JobCtrl, trigger graceful
	// shutdown of the exec builtin, and land the job in the cancelled state.
	require.Eventually(t, func() bool {
		st, err := srClient.Status(ctx, rr.Id)
		return err == nil && st.State == client.StateCancelled
	}, gracefulExit+3*time.Second, 50*time.Millisecond, "job did not reach cancelled state")

	st, err := srClient.Status(ctx, rr.Id)
	require.NoError(t, err)
	assert.Equal(t, client.StateCancelled.String(), st.State.String())
	assert.Equal(t, client.ErrorCancelled.String(), st.ErrorKind.String())
}

// TestCancelUnknownJobID verifies Cancel is a no-op (and not an error) for an
// unknown job id. This mirrors the contract exercised by
// Test_StepRunnerService_Cancel_BadID but over a real gRPC connection via the
// public basic client.
func TestCancelUnknownJobID(t *testing.T) {
	srClient, cleanup := startServerAndClient(t)
	defer cleanup()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	require.NoError(t, srClient.Cancel(ctx, "no-such-job"))
}

// startServerAndClient stands up a real gRPC StepRunner server backed by the
// public DI container and returns a connected basic client. The server and
// connection are torn down via t.Cleanup.
func startServerAndClient(t *testing.T) (*basic.StepRunnerClient, func()) {
	t.Helper()

	diContainer := di.NewContainer()
	svc, err := diContainer.StepRunnerService()
	require.NoError(t, err)

	listener, port := bldr.TCPPort(t).Listen("0")

	grpcServer := grpc.NewServer()
	proto.RegisterStepRunnerServer(grpcServer, svc)

	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		_ = grpcServer.Serve(listener)
	}()

	conn, err := grpc.NewClient("localhost:"+port, grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)

	cleanup := func() {
		_ = conn.Close()
		grpcServer.Stop()
		<-serveDone
	}
	t.Cleanup(cleanup)

	return basic.New(conn), cleanup
}
