package jobs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/api/internal/streamer/file"
	"gitlab.com/gitlab-org/step-runner/pkg/api/internal/test"
	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/proto"
)

const jobTimeout = time.Minute

type mockStep struct {
	stepResult *proto.StepResult
	err        error
	sleepTime  time.Duration
}

func (m *mockStep) Describe() string {
	return "mock step"
}

func (m *mockStep) Run(_ context.Context, _ *runner.StepsContext) (*proto.StepResult, error) {
	time.Sleep(m.sleepTime)
	return m.stepResult, m.err
}

// TODO: Replace this with a mockStepBuilder
func makeMockStep(status proto.StepResult_Status, err error, sleepTime time.Duration) *mockStep {
	return &mockStep{
		err:        err,
		sleepTime:  sleepTime,
		stepResult: &proto.StepResult{Status: status},
	}
}

func Test_New(t *testing.T) {
	jid := test.RandJobID()
	j, err := New(jid, t.TempDir(), jobTimeout, runner.NewJobCtrl(0), WithLogs(FileStreamer(t).Build()))
	require.NoError(t, err)
	t.Cleanup(j.Close)

	close(j.finishC)

	assert.Equal(t, jid, j.ID)
}

func jobFinished(j *Job) func() bool {
	return func() bool {
		stat := j.Status()
		return stat.Status == proto.StepResult_success || stat.Status == proto.StepResult_failure || stat.Status == proto.StepResult_cancelled
	}
}

func Test_CloseNoRun(t *testing.T) {
	j, err := New(test.RandJobID(), t.TempDir(), jobTimeout, runner.NewJobCtrl(0), WithLogs(FileStreamer(t).Build()))
	require.NoError(t, err)
	t.Cleanup(j.Close)

	go j.Close()

	assert.Eventually(t, jobFinished(j), time.Second*3, time.Millisecond*500)

	stat := j.Status()
	assert.Equal(t, proto.StepResult_cancelled, stat.Status)
	assert.Nil(t, stat.StartTime)
	assert.Nil(t, stat.StartTime)
	assert.Equal(t, context.Canceled.Error(), stat.Error.Message)
}

// Test_Close_NoRun_DoesNotWaitGracefulExit asserts that Close skips the
// GracefulExitDelay wait when Run was never called - there is nothing in flight
// to give a graceful exit to, so there is nothing to wait for.
func Test_Close_NoRun_DoesNotWaitGracefulExit(t *testing.T) {
	// Large graceful delay: if Close doesn't short-circuit, the test takes ~10s.
	gracefulDelay := 10 * time.Second
	j, err := New(test.RandJobID(), t.TempDir(), jobTimeout, runner.NewJobCtrl(gracefulDelay), WithLogs(FileStreamer(t).Build()))
	require.NoError(t, err)

	start := time.Now()
	j.Close()
	elapsed := time.Since(start)

	assert.Less(t, elapsed, gracefulDelay/2, "Close should return well under GracefulExitDelay when Run was never called")
	assert.Equal(t, proto.StepResult_cancelled, j.Status().Status)
	assert.NoDirExists(t, j.TmpDir)
}

func Test_runExitWait(t *testing.T) {
	const gracefulDelay = 2 * time.Second

	tests := map[string]struct {
		status proto.StepResult_Status
		want   time.Duration
	}{
		"Run never called returns zero":         {status: proto.StepResult_unspecified, want: 0},
		"Run in flight waits for graceful exit": {status: proto.StepResult_running, want: gracefulDelay + closeRunReturnBuffer},
		"Run completed still waits for finishC": {status: proto.StepResult_success, want: gracefulDelay + closeRunReturnBuffer},
		"Run failed still waits for finishC":    {status: proto.StepResult_failure, want: gracefulDelay + closeRunReturnBuffer},
		"Run cancelled still waits for finishC": {status: proto.StepResult_cancelled, want: gracefulDelay + closeRunReturnBuffer},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			j, err := New(test.RandJobID(), t.TempDir(), jobTimeout, runner.NewJobCtrl(gracefulDelay), WithLogs(FileStreamer(t).Build()))
			require.NoError(t, err)
			t.Cleanup(func() {
				close(j.finishC) // prevent Close's Eventually wait on non-unspecified statuses
				j.Close()
			})

			j.status = tt.status

			assert.Equal(t, tt.want, j.runExitWait())
		})
	}
}

func Test_Cancel(t *testing.T) {
	j, err := New(test.RandJobID(), t.TempDir(), jobTimeout, runner.NewJobCtrl(0), WithLogs(FileStreamer(t).Build()))
	require.NoError(t, err)
	t.Cleanup(j.Close)
	close(j.finishC) // prevent Close from blocking on cleanup

	j.Cancel()

	cancelled := func() bool {
		select {
		case <-j.jobCtrl.Cancelled():
			return true
		default:
			return false
		}
	}
	require.Eventually(t, cancelled, time.Second, 10*time.Millisecond, "expected JobCtrl cancel channel to be closed after Cancel")

	// calling Cancel multiple times must not panic
	assert.NotPanics(t, j.Cancel)
	assert.NotPanics(t, j.Cancel)
}

type osExecMockStep struct {
	cmd []string
}

func (m *osExecMockStep) Describe() string {
	return "os exec mock step"
}

func (m *osExecMockStep) Run(ctx context.Context, _ *runner.StepsContext) (*proto.StepResult, error) {
	cmd := exec.CommandContext(ctx, m.cmd[0], m.cmd[1:]...)
	err := cmd.Run()

	status := proto.StepResult_success
	if err != nil {
		status = proto.StepResult_failure
	}

	return &proto.StepResult{Status: status}, err
}

func Test_Run_Timeout(t *testing.T) {
	timeout := time.Millisecond * 250
	j, err := New(test.RandJobID(), t.TempDir(), timeout, runner.NewJobCtrl(0), WithLogs(FileStreamer(t).Build()))
	require.NoError(t, err)
	t.Cleanup(j.Close)

	stepsCtx, err := runner.NewStepsContext(&runner.GlobalContext{}, "foo", map[string]*structpb.Value{}, &runner.Environment{})
	require.NoError(t, err)

	step := osExecMockStep{cmd: []string{"sleep", "1"}}

	j.Run(stepsCtx, &step)

	stat := j.Status()
	assert.Equal(t, proto.StepResult_cancelled, stat.Status)
	assert.Regexp(t, regexp.MustCompile(`job .* cancelled:`), stat.Error.Message)
}

// In many cases it's impossible to test one without testing the other, so may as well do them both.
func Test_Run_Close(t *testing.T) {
	tests := map[string]struct {
		step       runner.Function
		wantErr    func(*Job) string
		wantStatus proto.StepResult_Status
		pre        func(*Job)
	}{
		"job runs to completion, success": {
			step:       makeMockStep(proto.StepResult_success, nil, 0),
			wantStatus: proto.StepResult_success,
			wantErr:    func(_ *Job) string { return "" },
		},
		"job runs to completion, failure": {
			step:       makeMockStep(proto.StepResult_failure, errors.New("FOO"), 0),
			wantStatus: proto.StepResult_failure,
			wantErr:    func(_ *Job) string { return "FOO" },
		},
		"job cancelled while running, final status is cancelled": {
			step:       makeMockStep(proto.StepResult_failure, errors.New("signal: killed"), time.Millisecond*100),
			wantStatus: proto.StepResult_cancelled,
			wantErr:    func(j *Job) string { return fmt.Sprintf("job %q cancelled: signal: killed", j.ID) },
		},
		"job cancelled before execution started": {
			step:       makeMockStep(proto.StepResult_failure, errors.New("signal: killed"), 0),
			wantStatus: proto.StepResult_cancelled,
			wantErr:    func(j *Job) string { return fmt.Sprintf("job %q cancelled: signal: killed", j.ID) },
			pre: func(j *Job) {
				j.mainCtxCancel()
			},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			j, err := New(test.RandJobID(), t.TempDir(), jobTimeout, runner.NewJobCtrl(0), WithLogs(FileStreamer(t).Build()))
			require.NoError(t, err)
			t.Cleanup(j.Close)

			if tt.pre != nil {
				tt.pre(j)
			}

			stepsCtx, err := runner.NewStepsContext(&runner.GlobalContext{}, "foo", map[string]*structpb.Value{}, &runner.Environment{})
			require.NoError(t, err)

			go j.Run(stepsCtx, tt.step)

			time.Sleep(time.Millisecond * 10) // make sure the job at least started running before closing it

			j.Close()

			assert.True(t, jobFinished(j)())
			assert.Equal(t, tt.wantStatus.String(), j.Status().Status.String())
			wantErr := tt.wantErr(j)
			if wantErr == "" {
				assert.NoError(t, j.err)
			} else {
				require.Error(t, j.err)
				assert.Contains(t, j.err.Error(), wantErr)
			}

			assert.NoDirExists(t, j.TmpDir)

			// actually running with a nil step should cause a nil pointer exception
			j.Run(nil, nil)
			// actually running Close again should not block (uses sync.Once)
			// Timeout increased to 200ms to account for Windows cleanup delay and race detector overhead
			assert.Eventually(t, func() bool {
				j.Close()
				return true
			}, time.Millisecond*200, time.Millisecond*50)
		})
	}
}

var data = [][]byte{
	[]byte("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n"),
	[]byte("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n"),
	[]byte("cccccccccccccccccccccccccccccccccc\n"),
}

// toIOWriter can be used to "cast" a func([]byte)(int, error) to an io.Writer.
type toIOWriter func([]byte) (int, error)

func (w toIOWriter) Write(p []byte) (int, error) { return w(p) }

func Test_FollowLogs(t *testing.T) {
	tests := map[string]struct {
		step        runner.Function
		writeErr    error
		wantErr     string
		wantWritten []byte
	}{
		"write error, incomplete logs written, error returned": {
			writeErr:    errors.New("POW!!!"),
			step:        makeMockStep(proto.StepResult_failure, errors.New("BLAMMO!!!"), 0),
			wantErr:     `following logs for job "[0-9a-f]{8}": streaming logs: POW!!!`,
			wantWritten: data[0],
		},
		"step execution error, logs written successfully, no error returned": {
			writeErr:    nil,
			step:        makeMockStep(proto.StepResult_cancelled, context.Canceled, 0),
			wantErr:     "",
			wantWritten: bytes.Join(data, nil),
		},
		"step execution succeeds, logs written successfully, no error returned": {
			writeErr:    nil,
			step:        makeMockStep(proto.StepResult_success, nil, 0),
			wantErr:     "",
			wantWritten: bytes.Join(data, nil),
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			gotWritten := bytes.Buffer{}

			job, err := New(test.RandJobID(), t.TempDir(), jobTimeout, runner.NewJobCtrl(0), WithLogs(FileStreamer(t).Build()))
			require.NoError(t, err)
			t.Cleanup(job.Close)

			go func() {
				for _, d := range data {
					_, err := job.logs.Write(d)
					assert.NoError(t, err)
				}
				stepsCtx, err := runner.NewStepsContext(&runner.GlobalContext{}, "foo", map[string]*structpb.Value{}, &runner.Environment{})
				require.NoError(t, err)
				job.Run(stepsCtx, tt.step)
			}()

			gotErr := job.FollowLogs(context.Background(), 0, toIOWriter(func(p []byte) (int, error) {
				n, err := gotWritten.Write(p)
				require.NoError(t, err)
				return n, tt.writeErr
			}))

			if tt.wantErr == "" {
				assert.NoError(t, gotErr)
			} else {
				assert.Error(t, gotErr)
				assert.Regexp(t, regexp.MustCompile(tt.wantErr), gotErr)
			}
			assert.Equal(t, string(tt.wantWritten), gotWritten.String())
		})
	}
}

// Test_FollowLogs_AfterRun verifies that FollowLogs returns cleanly after Run
// has completed. Run now cancels the job's main context on exit (so that
// derived contexts don't leak until Close is called); the log streamer must
// still serve any buffered data and return EOF independently of the main ctx.
func Test_FollowLogs_AfterRun(t *testing.T) {
	j, err := New(test.RandJobID(), t.TempDir(), jobTimeout, runner.NewJobCtrl(0), WithLogs(FileStreamer(t).Build()))
	require.NoError(t, err)
	t.Cleanup(j.Close)

	stepsCtx, err := runner.NewStepsContext(&runner.GlobalContext{}, "foo", map[string]*structpb.Value{}, &runner.Environment{})
	require.NoError(t, err)

	for _, d := range data {
		_, err := j.logs.Write(d)
		require.NoError(t, err)
	}

	// Run synchronously so the main ctx is already cancelled by the time we
	// call FollowLogs. This asserts that FollowLogs does not depend on j.Ctx.
	j.Run(stepsCtx, makeMockStep(proto.StepResult_success, nil, 0))
	require.Error(t, j.Ctx.Err(), "Run should cancel the main context on exit")

	gotWritten := bytes.Buffer{}
	err = j.FollowLogs(t.Context(), 0, &gotWritten)
	require.NoError(t, err)
	assert.Equal(t, string(bytes.Join(data, nil)), gotWritten.String())
}

func Test_Status(t *testing.T) {
	tests := map[string]struct {
		set      func(*Job)
		validate func(*testing.T, *proto.Status)
	}{
		"job not yet run": {
			set: func(j *Job) {
			},
			validate: func(t *testing.T, got *proto.Status) {
				assert.Equal(t, proto.StepResult_unspecified, got.Status)
				assert.Nil(t, got.StartTime)
				assert.Nil(t, got.EndTime)
				assert.Nil(t, got.Error)
			},
		},
		"job running": {
			set: func(j *Job) {
				j.status = proto.StepResult_running
				j.startTime = time.Now()
			},
			validate: func(t *testing.T, got *proto.Status) {
				assert.Equal(t, proto.StepResult_running, got.Status)
				assert.NotNil(t, got.StartTime)
				assert.Nil(t, got.EndTime)
				assert.Nil(t, got.Error)
			},
		},
		"job succeeded": {
			set: func(j *Job) {
				j.status = proto.StepResult_success
				j.startTime = time.Now()
				j.finishTime = j.startTime.Add(time.Second)
			},
			validate: func(t *testing.T, got *proto.Status) {
				assert.Equal(t, proto.StepResult_success, got.Status)
				assert.NotNil(t, got.StartTime)
				assert.NotNil(t, got.EndTime)
				assert.Nil(t, got.Error)
			},
		},
		"job failed": {
			set: func(j *Job) {
				j.status = proto.StepResult_failure
				j.startTime = time.Now()
				j.finishTime = j.startTime.Add(time.Second)
				j.err = errors.New("BLAMMO!!!")
			},
			validate: func(t *testing.T, got *proto.Status) {
				assert.Equal(t, proto.StepResult_failure, got.Status)
				assert.NotNil(t, got.StartTime)
				assert.NotNil(t, got.EndTime)
				require.NotNil(t, got.Error)
				assert.Equal(t, proto.StatusError_step_failure, got.Error.Kind)
				assert.Contains(t, got.Error.Message, "BLAMMO!!!")
			},
		},
		"job failed with internal error": {
			set: func(j *Job) {
				j.status = proto.StepResult_failure
				j.startTime = time.Now()
				j.finishTime = j.startTime.Add(time.Second)
				j.err = runner.NewStepRunnerError("panic in job execution: nil pointer")
			},
			validate: func(t *testing.T, got *proto.Status) {
				assert.Equal(t, proto.StepResult_failure, got.Status)
				require.NotNil(t, got.Error)
				assert.Equal(t, proto.StatusError_internal, got.Error.Kind)
				assert.Contains(t, got.Error.Message, "panic in job execution: nil pointer")
			},
		},
		"job cancelled with wrapped error": {
			set: func(j *Job) {
				j.status = proto.StepResult_cancelled
				j.startTime = time.Now()
				j.finishTime = j.startTime.Add(time.Second)
				j.err = fmt.Errorf("job %q cancelled: %w", "test-123", context.Canceled)
			},
			validate: func(t *testing.T, got *proto.Status) {
				assert.Equal(t, proto.StepResult_cancelled, got.Status)
				require.NotNil(t, got.Error)
				assert.Equal(t, proto.StatusError_cancelled, got.Error.Kind)
			},
		},
		"job cancelled after execution start": {
			set: func(j *Job) {
				j.status = proto.StepResult_cancelled
				j.startTime = time.Now()
				j.finishTime = j.startTime.Add(time.Second)
				j.err = context.Canceled
			},
			validate: func(t *testing.T, got *proto.Status) {
				assert.Equal(t, proto.StepResult_cancelled, got.Status)
				assert.NotNil(t, got.StartTime)
				assert.NotNil(t, got.EndTime)
				require.NotNil(t, got.Error)
				assert.Contains(t, got.Error.Message, context.Canceled.Error())
				assert.Equal(t, proto.StatusError_cancelled, got.Error.Kind)
			},
		},
		"job cancelled before execution start": {
			set: func(j *Job) {
				j.status = proto.StepResult_cancelled
				j.err = context.Canceled
			},
			validate: func(t *testing.T, got *proto.Status) {
				assert.Equal(t, proto.StepResult_cancelled, got.Status)
				assert.Nil(t, got.StartTime)
				assert.Nil(t, got.EndTime)
				require.NotNil(t, got.Error)
				assert.Contains(t, got.Error.Message, context.Canceled.Error())
				assert.Equal(t, proto.StatusError_cancelled, got.Error.Kind)
			},
		},
		"job timed out with wrapped error": {
			set: func(j *Job) {
				j.status = proto.StepResult_failure
				j.startTime = time.Now()
				j.finishTime = j.startTime.Add(time.Second)
				j.err = fmt.Errorf("job %q exceeded deadline: %w", "test-123", context.DeadlineExceeded)
			},
			validate: func(t *testing.T, got *proto.Status) {
				assert.Equal(t, proto.StepResult_failure, got.Status)
				require.NotNil(t, got.Error)
				assert.Equal(t, proto.StatusError_timeout, got.Error.Kind)
				assert.Contains(t, got.Error.Message, context.DeadlineExceeded.Error())
			},
		},
		"job timed out": {
			set: func(j *Job) {
				j.status = proto.StepResult_failure
				j.startTime = time.Now()
				j.finishTime = j.startTime.Add(time.Second)
				j.err = context.DeadlineExceeded
			},
			validate: func(t *testing.T, got *proto.Status) {
				assert.Equal(t, proto.StepResult_failure, got.Status)
				assert.NotNil(t, got.StartTime)
				assert.NotNil(t, got.EndTime)
				require.NotNil(t, got.Error)
				assert.Contains(t, got.Error.Message, context.DeadlineExceeded.Error())
				assert.Equal(t, proto.StatusError_timeout, got.Error.Kind)
			},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			j, err := New(test.RandJobID(), t.TempDir(), jobTimeout, runner.NewJobCtrl(0), WithLogs(FileStreamer(t).Build()))
			require.NoError(t, err)
			t.Cleanup(j.Close)

			close(j.finishC)

			tt.set(j)

			gotStat := j.Status()

			assert.Equal(t, j.ID, gotStat.Id)
			tt.validate(t, gotStat)
		})
	}
}

func Test_computeFinalStatus(t *testing.T) {
	tests := map[string]struct {
		incomingStatus proto.StepResult_Status
		incomingErr    error
		cancelled      bool
		wantStatus     proto.StepResult_Status
	}{
		"unspecified incoming status": {
			incomingStatus: proto.StepResult_unspecified,
			incomingErr:    nil,
			cancelled:      false,
			wantStatus:     proto.StepResult_failure,
		},
		"running incoming status": {
			incomingStatus: proto.StepResult_running,
			incomingErr:    nil,
			cancelled:      false,
			wantStatus:     proto.StepResult_failure,
		},
		"success incoming status": {
			incomingStatus: proto.StepResult_success,
			incomingErr:    nil,
			cancelled:      false,
			wantStatus:     proto.StepResult_success,
		},
		"cancelled incoming status": {
			incomingStatus: proto.StepResult_cancelled,
			incomingErr:    nil,
			cancelled:      false,
			wantStatus:     proto.StepResult_cancelled,
		},
		"failed incoming status, context cancelled error": {
			incomingStatus: proto.StepResult_failure,
			incomingErr:    context.Canceled,
			cancelled:      false,
			wantStatus:     proto.StepResult_cancelled,
		},
		"failed incoming status, context expired error": {
			incomingStatus: proto.StepResult_failure,
			incomingErr:    context.DeadlineExceeded,
			cancelled:      false,
			wantStatus:     proto.StepResult_cancelled,
		},
		"failed incoming status, signal killed error, context not canceled": {
			incomingStatus: proto.StepResult_failure,
			incomingErr:    errors.New("foo bar baz signal: killed"),
			cancelled:      false,
			wantStatus:     proto.StepResult_failure,
		},
		"failed incoming status, other error, context canceled": {
			incomingStatus: proto.StepResult_failure,
			incomingErr:    errors.New("foo bar baz"),
			cancelled:      true,
			wantStatus:     proto.StepResult_cancelled,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			j := Job{Ctx: ctx}
			if tt.cancelled {
				cancel()
			}

			sr := &proto.StepResult{Status: tt.incomingStatus}
			j.onRunCompletion(sr, tt.incomingErr)

			assert.Equal(t, tt.wantStatus.String(), j.status.String())
		})
	}
}

type FileStreamerBuilder struct {
	t *testing.T
}

func FileStreamer(t *testing.T) *FileStreamerBuilder {
	return &FileStreamerBuilder{
		t: t,
	}
}

func (b *FileStreamerBuilder) Build() *file.Streamer {
	streamer, err := file.New(filepath.Join(b.t.TempDir(), "logs"))
	require.NoError(b.t, err)

	b.t.Cleanup(func() {
		_ = streamer.Close()
	})

	return streamer
}
