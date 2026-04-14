package basic

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/connectivity"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"

	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
	"gitlab.com/gitlab-org/step-runner/proto"

	"gitlab.com/gitlab-org/step-runner/pkg/api/client"
	"gitlab.com/gitlab-org/step-runner/pkg/api/internal/test"
	"gitlab.com/gitlab-org/step-runner/pkg/api/internal/test/server"
)

func Test_StepRunnerClient_Status_ListJobs(t *testing.T) {
	echoStepPath := bldr.Project(t).Resource("integration_test/steps/echo")

	rr1 := test.RunRequest(t, fmt.Sprintf(`run:
  - name: hello_world
    func: %s
    inputs:
      echo: hello world
`, echoStepPath), nil, nil)
	rr1.Id = rr1.Id + "-1"

	rr2 := test.RunRequest(t, fmt.Sprintf(`run:
  - name: blabla
    func: %s
    inputs:
      echo: bla bla bla
`, echoStepPath), nil, nil)
	rr1.Id = rr1.Id + "-2"

	server := server.New(t).Serve()
	defer server.Stop()
	srClient := New(server.NewConnection())

	assert.NoError(t, srClient.Run(t.Context(), rr1))
	assert.NoError(t, srClient.Run(t.Context(), rr2))

	jobs, err := srClient.ListJobs(t.Context())
	assert.NoError(t, err)

	assert.Len(t, jobs, 2)
	for _, j := range jobs {
		assert.True(t, j.Id == rr1.Id || j.Id == rr2.Id)
		assert.True(t, j.State == client.StateRunning || j.State == client.StateSuccess)
		assert.Empty(t, j.Message)
		assert.True(t, j.StartTime.Before(time.Now()))
		assert.True(t, j.EndTime.IsZero() || j.EndTime.After(j.StartTime))
	}

	job, err := srClient.Status(t.Context(), rr1.Id)
	assert.NoError(t, err)

	// get the corresponding job from the ListJobs response
	j := jobs[0]
	if j.Id != job.Id {
		j = jobs[1]
	}
	assert.Equal(t, job, j)
	assert.NoError(t, srClient.Close(t.Context(), rr1.Id))
	assert.NoError(t, srClient.Close(t.Context(), rr2.Id))
}

const (
	runStepMsg = "\x1b[32;1mRunning step name=lorem\x1b[0;m\n"
	lorem      = `Lorem ipsum dolor sit amet, consectetur adipiscing elit, sed do eiusmod tempor incididunt ut labore et dolore magna aliqua. Ut enim ad minim veniam, quis nostrud exercitation ullamco laboris nisi ut aliquip ex ea commodo consequat. Duis aute irure dolor in reprehenderit in voluptate velit esse cillum dolore eu fugiat nulla pariatur. Excepteur sint occaecat cupidatat non proident, sunt in culpa qui officia deserunt mollit anim id est laborum.`
)

func Test_StepRunnerClient_FollowLogs_Success(t *testing.T) {
	echoStepPath := bldr.Project(t).Resource("integration_test/steps/echo")

	rr := test.RunRequest(t, fmt.Sprintf(`run:
  - name: lorem
    func: %s
    inputs:
      echo: "`+lorem+`"`, echoStepPath), nil, nil)

	server := server.New(t).Serve()
	defer server.Stop()
	srClient := New(server.NewConnection())

	assert.NoError(t, srClient.Run(t.Context(), rr))

	buf := bytes.Buffer{}
	n, err := srClient.FollowLogs(t.Context(), rr.Id, 0, &buf)

	assert.NoError(t, err)
	assert.Equal(t, int64(len(runStepMsg)+len(lorem)+1), n)
	assert.Equal(t, runStepMsg+lorem+"\n", buf.String())

	assert.NoError(t, srClient.Close(t.Context(), rr.Id))
}

type toWriter func([]byte) (int, error)

func (t toWriter) Write(p []byte) (int, error) { return t(p) }

func Test_StepRunnerClient_FollowLogs_Again(t *testing.T) {
	echoStepPath := bldr.Project(t).Resource("integration_test/steps/echo")

	rr := test.RunRequest(t, fmt.Sprintf(`run:
  - name: lorem
    func: %s
    inputs:
      echo: "`+lorem+`"`, echoStepPath), nil, nil)

	server := server.New(t).Serve()
	defer server.Stop()
	srClient := New(server.NewConnection())

	assert.NoError(t, srClient.Run(t.Context(), rr))

	buf := bytes.Buffer{}
	bytesToWrite := len(runStepMsg)
	writerWithErr := func(p []byte) (int, error) {
		if len(p) < bytesToWrite {
			bytesToWrite = len(p)
		}

		buf.Write(p[:bytesToWrite])
		return bytesToWrite, errors.New("pow")
	}

	n, err := srClient.FollowLogs(t.Context(), rr.Id, 0, toWriter(writerWithErr))

	assert.Error(t, err)
	assert.Equal(t, int64(bytesToWrite), n)
	assert.Equal(t, runStepMsg[:bytesToWrite], buf.String())

	n, err = srClient.FollowLogs(t.Context(), rr.Id, n, &buf)

	assert.NoError(t, err)
	assert.Equal(t, int64(bytesToWrite+len(lorem)+1), n)
	assert.Equal(t, runStepMsg[:bytesToWrite]+lorem+"\n", buf.String())
	assert.NoError(t, srClient.Close(t.Context(), rr.Id))
}

func Test_StepRunnerClient_WaitForReady(t *testing.T) {
	t.Run("aborts waiting for ready when parent context has deadline", func(t *testing.T) {
		srvr := server.New(t)
		conn := srvr.NewConnection()
		require.Eventually(t, func() bool { return conn.GetState() == connectivity.Idle }, 2*time.Second, 100*time.Millisecond)

		runRequest := test.RunRequest(t, `run:
      - name: hello_world
		script: echo "ghello wrold"`, nil, nil)

		// the timeout here should be less than the 5s timeout set inside Run.
		ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond*50)
		defer cancel()

		srClient := New(conn)
		err := srClient.Run(ctx, runRequest)
		require.Error(t, err)
		require.Equal(t, codes.DeadlineExceeded, status.Code(err))
	})

	t.Run("aborts waiting for ready when parent context does not have deadline", func(t *testing.T) {
		srvr := server.New(t)
		conn := srvr.NewConnection()
		require.Eventually(t, func() bool { return conn.GetState() == connectivity.Idle }, 2*time.Second, 100*time.Millisecond)

		runRequest := test.RunRequest(t, `run:
      - name: hello_world
		script: echo "ghello wrold"`, nil, nil)

		// the timeout here should be more than the 5s timeout set inside Run.

		srClient := New(conn)
		err := srClient.Run(t.Context(), runRequest)
		require.Error(t, err)
		require.Equal(t, codes.DeadlineExceeded, status.Code(err))
	})

	t.Run("blocks on send until server is ready", func(t *testing.T) {
		srvr := server.New(t)
		conn := srvr.NewConnection()
		require.Eventually(t, func() bool { return conn.GetState() == connectivity.Idle }, 2*time.Second, 100*time.Millisecond)

		srvr.Serve()

		runRequest := test.RunRequest(t, `run:
      - name: hello_world
        script: echo "hello world"`, nil, nil)

		srClient := New(conn)

		require.NoError(t, srClient.Run(t.Context(), runRequest))
		assert.NoError(t, srClient.Close(t.Context(), runRequest.Id))
	})
}

func Test_StepRunnerClient_Invalid_Timeout(t *testing.T) {
	rr := test.RunRequest(t, "", nil, nil)
	rr.Timeout = client.Ptr(-time.Second)

	// no need to start the server since the Run request will not be sent.
	server := server.New(t)
	srClient := New(server.NewConnection())

	require.ErrorContains(t, srClient.Run(t.Context(), rr), "invalid job timeout -1s")
}

func Test_StepRunnerClient_Context_TimesOut(t *testing.T) {
	sleepStepPath := bldr.Project(t).Resource("integration_test/steps/sleep")
	echoStepPath := bldr.Project(t).Resource("integration_test/steps/echo")

	step := fmt.Sprintf(`run:
  - name: before
    func: %s
    inputs:
      echo: "before sleeping"
  - name: pause
    func: %s
    inputs:
      seconds: 1
  - name: after
    func: %s
    inputs:
      echo: "after sleeping"`, echoStepPath, sleepStepPath, echoStepPath)

	rr := test.RunRequest(t, step, nil, nil)
	rr.Timeout = client.Ptr(time.Millisecond * 500)

	server := server.New(t,
		server.WithExecutor(func(delegate func()) { go delegate() }),
	).Serve()
	defer server.Stop()
	srClient := New(server.NewConnection())

	require.NoError(t, srClient.Run(t.Context(), rr))

	buf := bytes.Buffer{}
	_, err := srClient.FollowLogs(t.Context(), rr.Id, 0, &buf)
	require.NoError(t, err)

	assert.Contains(t, buf.String(), `Running step name=before`)
	assert.Contains(t, buf.String(), "before sleeping")
	assert.Contains(t, buf.String(), `Running step name=pause`)
	assert.NotContains(t, buf.String(), `Running step name=after`)
	assert.NotContains(t, buf.String(), "after sleeping")

	require.NoError(t, srClient.Close(t.Context(), rr.Id))
}

func Test_toProto(t *testing.T) {
	tests := map[string]struct {
		runRequest    *client.RunRequest
		expectError   bool
		errorContains string
		want          *proto.RunRequest
	}{
		"valid timeout": {
			runRequest: &client.RunRequest{
				Id:      "test-job-1",
				WorkDir: "/tmp/work",
				Env:     map[string]string{"KEY": "value"},
				Steps:   "test-steps",
				Timeout: client.Ptr(30 * time.Second),
			},
			expectError: false,
			want: &proto.RunRequest{
				Id:      "test-job-1",
				WorkDir: "/tmp/work",
				Env:     map[string]string{"KEY": "value"},
				Steps:   "test-steps",
				Job: &proto.Job{
					BuildDir: "/tmp/work",
					Timeout:  durationpb.New(30 * time.Second),
				},
			},
		},
		"invalid timeout zero": {
			runRequest: &client.RunRequest{
				Id:      "test-job-zero",
				WorkDir: "/tmp",
				Timeout: client.Ptr(time.Duration(0)),
			},
			expectError:   true,
			errorContains: "invalid job timeout 0s: must be greater than 0",
		},
		"invalid timeout negative 5 seconds": {
			runRequest: &client.RunRequest{
				Id:      "test-job-negative",
				WorkDir: "/tmp",
				Timeout: client.Ptr(-5 * time.Second),
			},
			expectError:   true,
			errorContains: "invalid job timeout -5s: must be greater than 0",
		},
		"missing timeout": {
			runRequest: &client.RunRequest{
				Id:      "test-no-timeout",
				WorkDir: "/tmp",
			},
			expectError: false,
			want: &proto.RunRequest{
				Id:      "test-no-timeout",
				WorkDir: "/tmp",
				Job: &proto.Job{
					BuildDir: "/tmp",
				},
			},
		},
		"with multiple variables": {
			runRequest: &client.RunRequest{
				Id:      "test-job-vars",
				WorkDir: "/tmp",
				Timeout: client.Ptr(10 * time.Second),
				Variables: []client.Variable{
					{
						Key:    "VAR1",
						Value:  "value1",
						File:   false,
						Masked: false,
					},
					{
						Key:    "VAR2",
						Value:  "secret-value",
						File:   false,
						Masked: true,
					},
					{
						Key:    "VAR3",
						Value:  "/path/to/file",
						File:   true,
						Masked: false,
					},
				},
			},
			expectError: false,
			want: &proto.RunRequest{
				Id:      "test-job-vars",
				WorkDir: "/tmp",
				Job: &proto.Job{
					BuildDir: "/tmp",
					Timeout:  durationpb.New(10 * time.Second),
					Variables: []*proto.Variable{
						{
							Key:    "VAR1",
							Value:  "value1",
							File:   false,
							Masked: false,
						},
						{
							Key:    "VAR2",
							Value:  "secret-value",
							File:   false,
							Masked: true,
						},
						{
							Key:    "VAR3",
							Value:  "/path/to/file",
							File:   true,
							Masked: false,
						},
					},
				},
			},
		},
		"with empty variables list": {
			runRequest: &client.RunRequest{
				Id:        "test-job-no-vars",
				WorkDir:   "/tmp",
				Timeout:   client.Ptr(10 * time.Second),
				Variables: []client.Variable{},
			},
			expectError: false,
			want: &proto.RunRequest{
				Id:      "test-job-no-vars",
				WorkDir: "/tmp",
				Job: &proto.Job{
					BuildDir: "/tmp",
					Timeout:  durationpb.New(10 * time.Second),
				},
			},
		},
		"with nil variables list": {
			runRequest: &client.RunRequest{
				Id:        "test-job-nil-vars",
				WorkDir:   "/tmp",
				Timeout:   client.Ptr(10 * time.Second),
				Variables: nil,
			},
			expectError: false,
			want: &proto.RunRequest{
				Id:      "test-job-nil-vars",
				WorkDir: "/tmp",
				Job: &proto.Job{
					BuildDir: "/tmp",
					Timeout:  durationpb.New(10 * time.Second),
				},
			},
		},
		"all fields populated": {
			runRequest: &client.RunRequest{
				Id:      "complete-job",
				WorkDir: "/workspace",
				Env: map[string]string{
					"PATH":   "/usr/bin",
					"HOME":   "/home/user",
					"CUSTOM": "custom-value",
				},
				Steps:   "step-definition",
				Timeout: client.Ptr(5 * time.Minute),
				Variables: []client.Variable{
					{
						Key:    "BUILD_ID",
						Value:  "12345",
						File:   false,
						Masked: false,
					},
				},
			},
			expectError: false,
			want: &proto.RunRequest{
				Id:      "complete-job",
				WorkDir: "/workspace",
				Env: map[string]string{
					"PATH":   "/usr/bin",
					"HOME":   "/home/user",
					"CUSTOM": "custom-value",
				},
				Steps: "step-definition",
				Job: &proto.Job{
					BuildDir: "/workspace",
					Timeout:  durationpb.New(5 * time.Minute),
					Variables: []*proto.Variable{
						{
							Key:    "BUILD_ID",
							Value:  "12345",
							File:   false,
							Masked: false,
						},
					},
				},
			},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			result, err := toProto(tt.runRequest)

			if tt.expectError {
				require.Error(t, err)
				assert.Nil(t, result)
				assert.ErrorContains(t, err, tt.errorContains)
			} else {
				require.NoError(t, err)
				assert.Equal(t, tt.want, result)
			}
		})
	}
}
