package extended

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"

	"gitlab.com/gitlab-org/step-runner/pkg/api/client"
	"gitlab.com/gitlab-org/step-runner/pkg/api/internal/test"
	"gitlab.com/gitlab-org/step-runner/pkg/api/internal/test/server"
)

type testDialer struct {
	dial func() *grpc.ClientConn
}

func (t *testDialer) Dial() (*grpc.ClientConn, error) { return t.dial(), nil }

func Test_StepRunnerClient_RunAndFollow_Success(t *testing.T) {
	echoStepPath := bldr.Project(t).Resource("integration_test/steps/echo")

	srvr := server.New(t).Serve()
	srClient, err := New(&testDialer{dial: srvr.NewConnection})
	require.NoError(t, err)
	//nolint:errcheck
	defer srClient.CloseConn()

	rr := test.RunRequest(t, fmt.Sprintf(`run:
  - name: test_file_variable
    func: %s
    inputs:
      echo: ${{ vars.MEGA }}
`, echoStepPath), nil, []client.Variable{
		{
			Key:   "MEGA",
			Value: "this is some secret garbage",
			File:  true,
		},
	})

	ctx := context.Background()

	logs := test.ClosableBuf{}
	out := FollowOutput{Logs: &logs}
	status, err := srClient.RunAndFollow(ctx, rr, &out)

	assert.NoError(t, err)
	assert.Equal(t, client.StateSuccess.String(), status.State.String())
	assert.Empty(t, status.Message)
	// Verify that the file variable path appears in logs (confirms temp file was created)
	assert.Contains(t, logs.String(), "step-runner-output-"+rr.Id)
}

func Test_StepRunnerClient_RunAndFollow_Cancelled(t *testing.T) {
	sleepStepPath := bldr.Project(t).Resource("integration_test/steps/sleep")

	asyncExecutor := func(delegate func()) { go delegate() }
	srvr := server.New(t, server.WithExecutor(asyncExecutor)).Serve()
	srClient, err := New(&testDialer{dial: srvr.NewConnection})
	require.NoError(t, err)
	//nolint:errcheck
	defer srClient.CloseConn()

	rr := test.RunRequest(t, fmt.Sprintf(`run:
  - name: bash
    func: %s
    inputs:
      seconds: 10
`, sleepStepPath), nil, nil)

	// NOTE: this cancels the client side, which ultimately calls Close() on the job and terminates it on the server
	// side. The sleep step will run for 10 seconds, but we timeout after 1 second.
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	logs := test.ClosableBuf{}
	out := FollowOutput{Logs: &logs}
	status, err := srClient.RunAndFollow(ctx, rr, &out)

	// cancellation takes time, so fetching the client status might not result in a cancelled state
	assert.Error(t, err)
	assert.Contains(t, []string{client.StateUnspecified.String(), client.StateRunning.String(), client.StateCancelled.String()}, status.State.String())
}

func Test_StepRunnerClient_RunAndFollow_Step_Fails(t *testing.T) {
	exitCodeStepPath := bldr.Project(t).Resource("integration_test/steps/exit")

	srvr := server.New(t).Serve()
	srClient, err := New(&testDialer{dial: srvr.NewConnection})
	require.NoError(t, err)
	//nolint:errcheck
	defer srClient.CloseConn()

	rr := test.RunRequest(t, fmt.Sprintf(`run:
  - name: bash
    func: %s
    inputs:
      code: 127
`, exitCodeStepPath), nil, nil)

	ctx := context.Background()

	logs := test.ClosableBuf{}
	out := FollowOutput{Logs: &logs}
	status, err := srClient.RunAndFollow(ctx, rr, &out)

	assert.NoError(t, err)
	assert.Equal(t, client.StateFailure.String(), status.State.String())
	assert.Contains(t, status.Message, `step "bash": exec: exit status 127`)
}

func Test_StepRunnerClient_RunAndFollow_Concurrent(t *testing.T) {
	ctx := context.Background()
	echoStepPath := bldr.Project(t).Resource("integration_test/steps/echo")

	srvr := server.New(t).Serve()
	srClient, err := New(&testDialer{dial: srvr.NewConnection})
	require.NoError(t, err)
	//nolint:errcheck
	defer srClient.CloseConn()

	wg := sync.WaitGroup{}
	wg.Add(2)

	go func() {
		defer wg.Done()
		rr := test.RunRequest(t, fmt.Sprintf(`run:
  - name: hello_world
    func: %s
    inputs:
        echo: hi
`, echoStepPath), nil, nil)
		rr.Id = rr.Id + "-1"

		logs := test.ClosableBuf{}
		out := FollowOutput{Logs: &logs}
		status, err := srClient.RunAndFollow(ctx, rr, &out)

		assert.NoError(t, err)
		assert.Equal(t, client.StateSuccess.String(), status.State.String())
		assert.Empty(t, status.Message)
		assert.Contains(t, logs.String(), "hi")
		assert.NotContains(t, logs.String(), "FOO=bar")
		assert.NotContains(t, logs.String(), "BAZ=blammo")
	}()

	step := fmt.Sprintf(`
run:
  - name: print_foo
    func: %s
    inputs:
      echo: FOO=${{ env.FOO }}
  - name: print_baz
    func: %s
    inputs:
      echo: BAZ=${{ env.BAZ }}`, echoStepPath, echoStepPath)

	go func() {
		defer wg.Done()

		rr := test.RunRequest(t, step, map[string]string{"FOO": "bar", "BAZ": "blammo"}, nil)
		rr.Id = rr.Id + "-2"

		logs := test.ClosableBuf{}
		out := FollowOutput{Logs: &logs}
		status, err := srClient.RunAndFollow(ctx, rr, &out)

		assert.NoError(t, err)
		assert.Equal(t, client.StateSuccess.String(), status.State.String())
		assert.Empty(t, status.Message)
		assert.Contains(t, logs.String(), "FOO=bar")
		assert.Contains(t, logs.String(), "BAZ=blammo")
		assert.NotContains(t, logs.String(), "meet steppy who is 1 likes {\"color\":\"red\"} and is hungry false")
	}()

	wg.Wait()
}

func Test_StepRunnerClient_RunAndFollow_LogsOnly(t *testing.T) {
	echoStepPath := bldr.Project(t).Resource("integration_test/steps/echo")

	srvr := server.New(t).Serve()
	srClient, err := New(&testDialer{dial: srvr.NewConnection})
	require.NoError(t, err)
	//nolint:errcheck
	defer srClient.CloseConn()

	rr := test.RunRequest(t, fmt.Sprintf(`run:
  - name: blabla
    func: %s
    inputs:
      echo: bla bla bla ${{ env.FOO }}
  - name: print_foo
    func: %s
    inputs:
      echo: FOO=${{ env.FOO }}
  - name: print_baz
    func: %s
    inputs:
      echo: BAZ=${{ env.BAZ }}
`, echoStepPath, echoStepPath, echoStepPath),
		map[string]string{
			"FOO": "bar",
			"BAZ": "blammo",
		}, nil)

	ctx := context.Background()

	logs := test.ClosableBuf{}
	out := FollowOutput{Logs: &logs}
	status, err := srClient.RunAndFollow(ctx, rr, &out)

	assert.NoError(t, err)
	assert.Equal(t, client.StateSuccess.String(), status.State.String())
	assert.Empty(t, status.Message)
	assert.Contains(t, logs.String(), "bla bla bla bar")
	assert.Contains(t, logs.String(), "FOO=bar")
	assert.Contains(t, logs.String(), "BAZ=blammo")
}
