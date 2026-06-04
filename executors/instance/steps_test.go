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
	wantDir := fmt.Sprintf("/tmp/step-runner-%d", jobID)
	wantSocket := wantDir + "/step-runner.sock"

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	client := executors.NewMockClient(t)

	// serveDone closes when the serve command's Run returns, letting us assert
	// that closing the connection actually terminates step-runner.
	serveDone := make(chan struct{})
	var serveCommand string
	client.EXPECT().Run(mock.Anything, mock.Anything).RunAndReturn(
		runHandler(common.AppVersion.Version, func(ctx context.Context, opts executors.RunOptions) error {
			serveCommand = opts.Command
			fmt.Fprintf(opts.Stdout, "step-runner is listening on socket %s\n", wantSocket)
			// Emulate the remote `cat` keepalive: block until stdin reaches EOF
			// (the write end is closed) or the context is cancelled.
			defer close(serveDone)
			_, _ = io.Copy(io.Discard, opts.Stdin)
			return nil
		}),
	)

	dial, err := newTestStepsExecutor(jobID, client).Connect(ctx)
	require.NoError(t, err)
	require.NotNil(t, dial)

	// serve creates a private socket directory and runs step-runner in the
	// background tied to a stdin keepalive.
	assert.Contains(t, serveCommand, "mkdir -m 700 '"+wantDir+"'")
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

	// Closing the returned connection must terminate step-runner by closing the
	// serve command's stdin (EOF), so the serve Run returns.
	require.NoError(t, conn.Close())
	select {
	case <-serveDone:
	case <-time.After(5 * time.Second):
		t.Fatal("closing the connection did not terminate step-runner")
	}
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
			fmt.Fprintf(opts.Stdout, "step-runner is listening on socket /tmp/step-runner-1/step-runner.sock\n")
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

func TestConnect_unexpectedSocket(t *testing.T) {
	client := executors.NewMockClient(t)
	client.EXPECT().Run(mock.Anything, mock.Anything).RunAndReturn(
		runHandler(common.AppVersion.Version, func(ctx context.Context, opts executors.RunOptions) error {
			// step-runner reports a socket different from the one we passed.
			fmt.Fprintf(opts.Stdout, "step-runner is listening on socket /tmp/somewhere-else.sock\n")
			<-ctx.Done()
			return ctx.Err()
		}),
	)

	dial, err := newTestStepsExecutor(1, client).Connect(t.Context())
	require.Error(t, err)
	assert.Nil(t, dial)
	assert.ErrorContains(t, err, "unexpected socket")
}

func TestConnect_dialError(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	client := executors.NewMockClient(t)
	client.EXPECT().Run(mock.Anything, mock.Anything).RunAndReturn(
		runHandler(common.AppVersion.Version, func(ctx context.Context, opts executors.RunOptions) error {
			fmt.Fprintf(opts.Stdout, "step-runner is listening on socket /tmp/step-runner-1/step-runner.sock\n")
			<-ctx.Done()
			return ctx.Err()
		}),
	)
	client.EXPECT().DialRun(mock.Anything, mock.Anything).
		Return(nil, fmt.Errorf("dial failed")).Once()

	dial, err := newTestStepsExecutor(1, client).Connect(ctx)
	require.NoError(t, err)

	conn, err := dial()
	assert.Nil(t, conn)
	require.Error(t, err)
	assert.ErrorContains(t, err, "dialing step-runner proxy")
	assert.ErrorContains(t, err, "dial failed")
}

type errCloser struct {
	io.ReadWriteCloser
	err error
}

func (c errCloser) Close() error { return c.err }

func TestServeConn_ClosePropagatesErrorAndStopsServe(t *testing.T) {
	stopR, stopW := io.Pipe()
	sentinel := fmt.Errorf("close failed")
	c := &serveConn{ReadWriteCloser: errCloser{err: sentinel}, stop: stopW}

	require.ErrorIs(t, c.Close(), sentinel)

	// stop pipe must have been closed (serve stdin EOF), so a read returns EOF.
	_, err := stopR.Read(make([]byte, 1))
	assert.ErrorIs(t, err, io.EOF)
}

func TestShellQuote(t *testing.T) {
	tests := map[string]string{
		"":                  "''",
		"gitlab-runner":     "'gitlab-runner'",
		"/tmp/my runner/gr": "'/tmp/my runner/gr'",
		"it's":              `'it'\''s'`,
		"a'b'c":             `'a'\''b'\''c'`,
	}
	for in, want := range tests {
		assert.Equalf(t, want, shellQuote(in), "shellQuote(%q)", in)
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
		"os/arch only": {
			output:     "OS/Arch:      windows/amd64\n",
			wantOSArch: "windows/amd64",
		},
		"no space after prefix": {
			output:      "Version:1.2.3\n",
			wantVersion: "1.2.3",
		},
		"duplicate version lines, last wins": {
			output:      "Version:      1.0.0\nVersion:      2.0.0\n",
			wantVersion: "2.0.0",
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
