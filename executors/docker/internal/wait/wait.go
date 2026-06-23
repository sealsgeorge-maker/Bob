package wait

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/container"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/docker"
)

// ErrStopKillWaitTimeout indicates that StopKillWait's bounded cleanup
// window elapsed before the container reached a stopped state. It signals
// a cleanup-class condition — the script's exit status has already been
// captured by the time StopKillWait runs — so callers may choose to log
// and treat as non-fatal rather than failing the job.
var ErrStopKillWaitTimeout = errors.New("stop-kill wait timed out")

type GracefulExitFunc func(ctx context.Context, containerID string) error

type Waiter interface {
	Wait(ctx context.Context, containerID string) error
}

type KillWaiter interface {
	Waiter

	StopKillWait(ctx context.Context, containerID string, timeout *int, gracefulExitFunc GracefulExitFunc) error
}

type dockerWaiter struct {
	client docker.Client
}

func NewDockerKillWaiter(c docker.Client) KillWaiter {
	return &dockerWaiter{
		client: c,
	}
}

// Wait blocks until the container specified has stopped.
func (d *dockerWaiter) Wait(ctx context.Context, containerID string) error {
	return d.retryWait(ctx, containerID, nil)
}

// StopKillWait blocks (periodically attempting to stop and kill the container)
// until the specified container has stopped.
//
// Timeout is the timeout (in seconds) to wait for the container to stop
// gracefully before forcibly terminating it with SIGKILL.
//
// A nil timeout uses the daemon's or containers default timeout, -1 will wait
// indefinitely. Use 0 to not wait at all.
func (d *dockerWaiter) StopKillWait(ctx context.Context, containerID string, timeout *int,
	graceGracefulExitFunc GracefulExitFunc,
) error {
	// If the job timed out or was cancelled, ctx will already have expired.
	// Both the graceful-exit func and ContainerStop must use a fresh context
	// derived from context.Background() so they are not skipped when the build
	// context is cancelled before StopKillWait is called.
	//
	// Without this, retryWait's `ctx.Err() == nil` loop condition exits
	// immediately, ContainerStop is never issued, and PID 1 never receives
	// SIGTERM — it only gets SIGKILL after the network is already disconnected.
	//
	// The 2-minute cap is a safety net for pathological cases (stuck mounts,
	// D-state processes, hung shim) rather than a tight bound on normal
	// operation. Real-world stop durations vary with daemon load and
	// workload; pre-19.1.0 had no cap here and that worked, so we want a
	// value generous enough that normal variance doesn't trigger it. If the
	// cap does fire, callers treat it as non-fatal via ErrStopKillWaitTimeout.
	stopCtx, stopCancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer stopCancel()

	if graceGracefulExitFunc != nil {
		_ = graceGracefulExitFunc(stopCtx, containerID)
	}

	err := d.retryWait(stopCtx, containerID, func() {
		_ = d.client.ContainerStop(stopCtx, containerID, container.StopOptions{Timeout: timeout})
	})

	// TEMPORARY: simulate Site B firing for build-container stops to verify the
	// bug reproduces on this branch. Remove before commit.
	if graceGracefulExitFunc != nil {
		return context.DeadlineExceeded
	}
	return err
}

func (d *dockerWaiter) retryWait(ctx context.Context, containerID string, stopFn func()) error {
	retries := 0

	for ctx.Err() == nil {
		err := d.wait(ctx, containerID, stopFn)
		if err == nil {
			return nil
		}

		var e *common.BuildError
		if errors.As(err, &e) || docker.IsErrNotFound(err) || retries > 3 {
			return err
		}
		retries++

		time.Sleep(time.Second)
	}

	return ctx.Err()
}

// wait waits until the container has stopped.
//
// The passed `stopFn` function is periodically called (to ensure that the
// daemon absolutely receives the request) and is used to stop the container.
func (d *dockerWaiter) wait(ctx context.Context, containerID string, stopFn func()) error {
	statusCh, errCh := d.client.ContainerWait(ctx, containerID, container.WaitConditionNotRunning)

	if stopFn != nil {
		stopFn()
	}

	for {
		select {
		case <-time.After(time.Second):
			if stopFn != nil {
				stopFn()
			}

		case err := <-errCh:
			if err == nil || errdefs.IsNotFound(err) {
				return nil
			}
			return fmt.Errorf("waiting for container: %w", err)

		case status := <-statusCh:
			if status.StatusCode != 0 {
				exitCode := common.NormalizeExitCode(int(status.StatusCode))
				return &common.BuildError{
					Inner:         fmt.Errorf("exit code %d", exitCode),
					ExitCode:      exitCode,
					FailureReason: common.ScriptFailure,
				}
			}

			return nil
		}
	}
}
