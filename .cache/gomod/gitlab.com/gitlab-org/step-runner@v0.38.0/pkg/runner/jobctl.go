package runner

import (
	"context"
	"sync"
	"time"
)

// JobCtrl holds process lifecycle controls for a job, including the signal channel
// used to communicate cancellation to running steps and the grace period before
// the step should forcibly exit after cancellation.
//
// JobCtrl must be constructed via NewJobCtrl. Using a zero-value JobCtrl is a
// programming error and will panic.
type JobCtrl struct {
	GracefulExitDelay time.Duration
	cancelC           chan struct{}
	cancelOnce        sync.Once
}

// NewJobCtrl creates a JobCtrl with the given graceful exit delay.
// The delay controls how long a step has to exit cleanly after receiving
// a cancellation signal before it is force-killed.
func NewJobCtrl(gracefulExitDelay time.Duration) *JobCtrl {
	return &JobCtrl{
		GracefulExitDelay: gracefulExitDelay,
		cancelC:           make(chan struct{}),
	}
}

// Cancelled returns a channel that is closed when the job has been cancelled.
func (j *JobCtrl) Cancelled() <-chan struct{} { return j.cancelC }

// RequestCancel signals all running steps to cancel. It is idempotent and
// safe to call from multiple goroutines.
func (j *JobCtrl) RequestCancel() {
	j.cancelOnce.Do(func() { close(j.cancelC) })
}

// ListenCancel returns a context derived from ctx that is cancelled when either
// the parent ctx is cancelled or RequestCancel is called on this JobCtrl. The
// caller must invoke the returned cancel func to release resources.
func (j *JobCtrl) ListenCancel(ctx context.Context) (context.Context, context.CancelFunc) {
	cancelCtx, cancel := context.WithCancel(ctx)
	go func() {
		select {
		case <-j.Cancelled():
			cancel()
		case <-cancelCtx.Done():
		}
	}()
	return cancelCtx, cancel
}
