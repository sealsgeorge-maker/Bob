//go:build !integration

package instance

import (
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/buildlogger"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	"gitlab.com/gitlab-org/gitlab-runner/executors"
)

func newTestStepsExecutor(jobID int64, client executors.Client) *executor {
	e := &executor{client: client}
	e.ExecutorOptions.Shell = common.ShellScriptInfo{
		Shell:         "bash",
		RunnerCommand: "gitlab-runner",
	}
	e.Build = &common.Build{Job: spec.Job{ID: jobID}}
	e.BuildLogger = buildlogger.New(nil, logrus.WithFields(logrus.Fields{}), buildlogger.Options{})
	return e
}

// versionOutput mimics `gitlab-runner --version` for the given version, on a
// linux/amd64 instance.
func versionOutput(version string) string {
	return fmt.Sprintf("Version:      %s\nGit revision: abcdef\nOS/Arch:      linux/amd64\n", version)
}

// runHandler routes the mocked client.Run calls: `--version` returns the given
// version output, `steps serve` defers to the serve callback.
func runHandler(version string, serve func(ctx context.Context, opts executors.RunOptions) error) func(context.Context, executors.RunOptions) error {
	return func(ctx context.Context, opts executors.RunOptions) error {
		switch {
		case strings.Contains(opts.Command, "--version"):
			if opts.Stdout != nil {
				_, _ = io.WriteString(opts.Stdout, versionOutput(version))
			}
			return nil
		case strings.Contains(opts.Command, "steps serve"):
			return serve(ctx, opts)
		default:
			return fmt.Errorf("unexpected command: %s", opts.Command)
		}
	}
}

func TestConnect(t *testing.T) {
	const jobID int64 = 42
	wantSocket := fmt.Sprintf("/tmp/step-runner-%d.sock", jobID)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	client := executors.NewMockClient(t)

	var serveCommand string
	client.EXPECT().Run(mock.Anything, mock.Anything).RunAndReturn(
		runHandler(common.AppVersion.Version, func(ctx context.Context, opts executors.RunOptions) error {
			serveCommand = opts.Command
			fmt.Fprintf(opts.Stdout, "step-runner is listening on socket %s\n", wantSocket)
			<-ctx.Done()
			return ctx.Err()
		}),
	)

	dial, err := newTestStepsExecutor(jobID, client).Connect(ctx)
	require.NoError(t, err)
	require.NotNil(t, dial)

	// serve runs step-runner in the background tied to a stdin keepalive, after
	// clearing any stale socket.
	assert.Contains(t, serveCommand, "rm -f '"+wantSocket+"'")
	assert.Contains(t, serveCommand, "steps serve --socket '"+wantSocket+"'")

	serverConn, clientConn := net.Pipe()
	defer serverConn.Close()

	var proxyCommand string
	client.EXPECT().DialRun(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, command string) (net.Conn, error) {
			proxyCommand = command
			return clientConn, nil
		},
	).Once()

	conn, err := dial()
	require.NoError(t, err)
	assert.Contains(t, proxyCommand, "steps proxy --socket '"+wantSocket+"'")

	// Closing the returned connection terminates step-runner via its stdin pipe.
	require.NoError(t, conn.Close())
}

func TestConnect_serveExitsBeforeReady(t *testing.T) {
	client := executors.NewMockClient(t)
	client.EXPECT().Run(mock.Anything, mock.Anything).RunAndReturn(
		runHandler(common.AppVersion.Version, func(ctx context.Context, opts executors.RunOptions) error {
			return fmt.Errorf("boom")
		}),
	)

	dial, err := newTestStepsExecutor(1, client).Connect(t.Context())
	require.Error(t, err)
	assert.Nil(t, dial)
	assert.ErrorContains(t, err, "step-runner serve exited before becoming ready")
}

func TestConnect_noRunnerCommand(t *testing.T) {
	e := newTestStepsExecutor(1, executors.NewMockClient(t))
	e.ExecutorOptions.Shell.RunnerCommand = ""

	dial, err := e.Connect(t.Context())
	require.Error(t, err)
	assert.Nil(t, dial)
}

func TestConnect_missingRunnerBinary(t *testing.T) {
	client := executors.NewMockClient(t)
	client.EXPECT().Run(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, opts executors.RunOptions) error {
			return fmt.Errorf("sh: gitlab-runner: command not found")
		},
	).Once()

	dial, err := newTestStepsExecutor(1, client).Connect(t.Context())
	require.Error(t, err)
	assert.Nil(t, dial)
	assert.ErrorContains(t, err, "gitlab-runner is installed on the instance image")
}

func TestConnect_windowsInstance(t *testing.T) {
	client := executors.NewMockClient(t)
	client.EXPECT().Run(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, opts executors.RunOptions) error {
			fmt.Fprintf(opts.Stdout, "Version:      %s\nOS/Arch:      windows/amd64\n", common.AppVersion.Version)
			return nil
		},
	).Once()

	dial, err := newTestStepsExecutor(1, client).Connect(t.Context())
	require.Error(t, err)
	assert.Nil(t, dial)
	assert.ErrorContains(t, err, "not supported on windows")
}

func TestConnect_versionMismatchWarnsButProceeds(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	client := executors.NewMockClient(t)
	client.EXPECT().Run(mock.Anything, mock.Anything).RunAndReturn(
		runHandler("0.0.0-different", func(ctx context.Context, opts executors.RunOptions) error {
			fmt.Fprintf(opts.Stdout, "step-runner is listening on socket /tmp/x.sock\n")
			<-ctx.Done()
			return ctx.Err()
		}),
	)

	dial, err := newTestStepsExecutor(1, client).Connect(ctx)
	require.NoError(t, err)
	assert.NotNil(t, dial)
}

func TestConnect_contextCancelledBeforeReady(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())

	client := executors.NewMockClient(t)
	started := make(chan struct{})
	client.EXPECT().Run(mock.Anything, mock.Anything).RunAndReturn(
		runHandler(common.AppVersion.Version, func(ctx context.Context, opts executors.RunOptions) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		}),
	)

	errCh := make(chan error, 1)
	go func() {
		_, err := newTestStepsExecutor(1, client).Connect(ctx)
		errCh <- err
	}()

	<-started
	cancel()

	select {
	case err := <-errCh:
		assert.ErrorIs(t, err, context.Canceled)
	case <-time.After(5 * time.Second):
		t.Fatal("Connect did not return after context cancellation")
	}
}

func TestParseRunnerVersion(t *testing.T) {
	tests := map[string]struct {
		output      string
		wantVersion string
		wantOSArch  string
	}{
		"full output": {
			output:      "Version:      17.5.0\nGit revision: abcdef\nOS/Arch:      linux/arm64\n",
			wantVersion: "17.5.0",
			wantOSArch:  "linux/arm64",
		},
		"version only": {
			output:      "Version:      1.2.3\n",
			wantVersion: "1.2.3",
		},
		"empty": {},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			version, osArch := parseRunnerVersion(tt.output)
			assert.Equal(t, tt.wantVersion, version)
			assert.Equal(t, tt.wantOSArch, osArch)
		})
	}
}
