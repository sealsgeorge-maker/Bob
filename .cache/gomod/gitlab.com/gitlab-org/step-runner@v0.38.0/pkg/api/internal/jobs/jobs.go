package jobs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path"
	"sync"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"gitlab.com/gitlab-org/step-runner/pkg/api/internal/streamer/file"
	"gitlab.com/gitlab-org/step-runner/pkg/api/internal/streamer/logpipeline"
	"gitlab.com/gitlab-org/step-runner/pkg/fileutil"
	"gitlab.com/gitlab-org/step-runner/pkg/precond"
	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	rlog "gitlab.com/gitlab-org/step-runner/pkg/runner/log"
	"gitlab.com/gitlab-org/step-runner/proto"
)

// closeRunReturnBuffer is added on top of GracefulExitDelay in Close() to give
// Function.Run time to observe the killed process and return, before we time out
// and mark the job cancelled ourselves.
const closeRunReturnBuffer = 500 * time.Millisecond

type Job struct {
	TmpDir  string
	WorkDir string
	Ctx     context.Context // Cancelled when Run exits or Close is called, whichever comes first.
	ID      string          // The ID of the job to run/being run. Must be unique. Typically this will be the CI job ID.

	mainCtxCancel func()    // Used to cancel the Ctx.
	err           error     // Captures any error returned when executing steps.
	startTime     time.Time // time when the job starts execution.
	finishTime    time.Time // time when the job finishes execution.
	mux           sync.RWMutex
	finishC       chan struct{}
	runOnce       sync.Once
	closeOnce     sync.Once

	// logs is retained for FollowLogs (Follow is read-side). The
	// pipeline owns the close lifecycle.
	logs        *file.Streamer
	logPipeline *logpipeline.LogPipeline

	// maskedPhrases is set by WithMaskedPhrases and feeds logpipeline.Config.
	maskedPhrases []string

	status  proto.StepResult_Status
	jobCtrl *runner.JobCtrl // Process lifecycle controls shared with running steps.
}

func New(jobID, workDir string, timeout time.Duration, jobCtrl *runner.JobCtrl, options ...func(*Job)) (*Job, error) {
	precond.MustNotBeNil(jobCtrl, "job requires a non-nil JobCtrl")

	if workDir == "" {
		osWorkDir, err := os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("could not determine working directory: %w", err)
		}
		workDir = osWorkDir
	}

	if err := os.MkdirAll(workDir, 0o700); err != nil {
		return nil, fmt.Errorf("creating workdir %q: %w", workDir, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)

	job := &Job{
		TmpDir:        "",
		WorkDir:       workDir,
		ID:            jobID,
		Ctx:           ctx,
		mainCtxCancel: cancel,
		logs:          nil,
		status:        proto.StepResult_unspecified,
		finishC:       make(chan struct{}),
		jobCtrl:       jobCtrl,
	}

	for _, opt := range options {
		opt(job)
	}

	if job.logs == nil {
		job.TmpDir = path.Join(os.TempDir(), "step-runner-output-"+jobID)
		if err := os.MkdirAll(job.TmpDir, 0o700); err != nil {
			return nil, fmt.Errorf("creating tmpdir %q: %w", job.TmpDir, err)
		}

		logs, err := file.New(path.Join(job.TmpDir, "logs"))
		if err != nil {
			_ = os.RemoveAll(job.TmpDir)
			return nil, fmt.Errorf("creating log file: %w", err)
		}

		job.logs = logs
	}

	job.logPipeline = logpipeline.New(logpipeline.Config{
		Sink:          job.logs,
		MaskedPhrases: job.maskedPhrases,
	})

	return job, nil
}

// Logs returns the Job's stdout and stderr writers (in that order).
func (j *Job) Logs() (io.Writer, io.Writer) { return j.logPipeline.Stdout(), j.logPipeline.Stderr() }

// Run actually starts execution of the steps request and captures the result. It is intended to be run in a
// goroutine.
func (j *Job) Run(stepsCtx *runner.StepsContext, step runner.Function) {
	j.runOnce.Do(func() {
		defer func() {
			stepsCtx.Cleanup()
			_ = j.logPipeline.Close()
			j.mainCtxCancel()
			close(j.finishC)
		}()

		j.mux.Lock()
		j.startTime = time.Now()
		j.status = proto.StepResult_running
		j.mux.Unlock()

		ctx := rlog.NewContext(j.Ctx, j.logPipeline.Rlog(), stepsCtx.GetEnv(runner.LogLevelEnvName))

		result, err := step.Run(ctx, stepsCtx)
		j.onRunCompletion(result, err)

		j.mux.RLock()
		runErr := j.err
		j.mux.RUnlock()

		if runErr != nil {
			log.Printf("an error occurred executing job %q: %s", j.ID, runErr.Error())
		}
	})
}

func (j *Job) onRunCompletion(stepResult *proto.StepResult, err error) {
	j.mux.Lock()
	defer j.mux.Unlock()

	j.finishTime = time.Now()

	switch stepResult.Status {
	case proto.StepResult_unspecified:
		j.err = fmt.Errorf("job %q did not start running: %w", j.ID, err)
		j.status = proto.StepResult_failure
	case proto.StepResult_running:
		j.err = fmt.Errorf("job %q did not finish running: %w", j.ID, err)
		j.status = proto.StepResult_failure
	case proto.StepResult_failure:
		// Job cancellation or timeout can manifest as exec.Cmd.Run() returning a context.Cancelled,
		// context.DeadlineExceeded, or some other error. In the latter case we need to look at the context
		// itself to see if it was cancelled.
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || j.Ctx.Err() != nil {
			j.err = fmt.Errorf("job %q cancelled: %w", j.ID, err)
			j.status = proto.StepResult_cancelled
			return
		}
		fallthrough
	default:
		j.err = err
		j.status = stepResult.Status
	}
}

// Cancel sends a cancellation request to the job, giving steps a chance to exit gracefully.
func (j *Job) Cancel() { j.jobCtrl.RequestCancel() }

// Close cancels jobs (if still running) and cleans up all resources associated with managing the job.
func (j *Job) Close() {
	j.closeOnce.Do(func() {
		j.mainCtxCancel()

		t := time.NewTimer(j.runExitWait())
		defer t.Stop()

		// block until Run has exited
		select {
		case <-j.finishC:
		case <-t.C:
			j.mux.Lock()
			defer j.mux.Unlock()
			if j.status == proto.StepResult_unspecified {
				j.status = proto.StepResult_cancelled
			}
			if j.err == nil {
				j.err = context.Canceled
			}
		}

		_ = fileutil.RetryRemoveAll(j.TmpDir)
	})
}

// if Run() was never called, don't wait for finishC to be closed.
func (j *Job) runExitWait() time.Duration {
	j.mux.RLock()
	defer j.mux.RUnlock()

	if j.status == proto.StepResult_unspecified {
		return 0
	}

	return j.jobCtrl.GracefulExitDelay + closeRunReturnBuffer
}

// FollowLogs writes the stdout/stderr captured from running steps to the supplied writer.
// The function blocks until the steps are run and logs are written to the writer.
// Errors returned are indicative of failure to write to the writer, not failure of running steps.
func (j *Job) FollowLogs(ctx context.Context, offset int64, writer io.Writer) error {
	if err := j.logs.Follow(ctx, offset, writer); err != nil {
		return fmt.Errorf("following logs for job %q: %w", j.ID, err)
	}
	return nil
}

// Status returns a proto.Status representing the current state of the job.
func (j *Job) Status() *proto.Status {
	j.mux.RLock()
	defer j.mux.RUnlock()

	st := proto.Status{
		Id:     j.ID,
		Status: j.status,
	}

	if !j.startTime.IsZero() {
		st.StartTime = timestamppb.New(j.startTime)
	}

	if !j.finishTime.IsZero() {
		st.EndTime = timestamppb.New(j.finishTime)
	}

	if j.err != nil {
		// Deprecated Message field is still populated for clients that
		// predate Error; new clients should read Error.Message.
		st.Message = j.err.Error() //nolint:staticcheck // backwards compatibility
		st.Error = toStatusError(j.err)
	}

	return &st
}

// toStatusError builds a proto.StatusError from an error, classifying it
// into a StatusError_ErrorKind for clients to act on.
func toStatusError(err error) *proto.StatusError {
	se := &proto.StatusError{Message: err.Error()}
	var sre *runner.StepRunnerError
	switch {
	case errors.As(err, &sre):
		se.Kind = proto.StatusError_internal
	case errors.Is(err, context.DeadlineExceeded):
		se.Kind = proto.StatusError_timeout
	case errors.Is(err, context.Canceled):
		se.Kind = proto.StatusError_cancelled
	default:
		se.Kind = proto.StatusError_step_failure
	}
	return se
}

func WithLogs(logs *file.Streamer) func(*Job) {
	return func(j *Job) {
		j.logs = logs
	}
}

// WithMaskedPhrases supplies pre-known secrets to scrub from the Job's
// log output, typically values of CI variables marked masked=true.
func WithMaskedPhrases(phrases []string) func(*Job) {
	return func(j *Job) {
		j.maskedPhrases = append(j.maskedPhrases, phrases...)
	}
}
