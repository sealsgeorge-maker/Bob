package wait

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	"github.com/sirupsen/logrus"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/docker"
	"gitlab.com/gitlab-org/labkit/fields"
)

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
// A nil timeout uses the daemon's or container's default timeout, -1 will wait
// indefinitely. Use 0 to not wait at all.
func (d *dockerWaiter) StopKillWait(ctx context.Context, containerID string, timeout *int,
	gracefulExitFunc GracefulExitFunc,
) error {
	viaGracePeriod := ctx.Err() != nil
	defer logStopKillDuration(time.Now(), containerID, viaGracePeriod)

	// Detach from the caller's context so cleanup runs to completion
	// regardless of mid-operation cancellation. When the caller's context is
	// already canceled at entry, apply a bounded grace period; anything not
	// finished within it is cleaned up by executor.Cleanup.
	stopCtx := context.WithoutCancel(ctx)
	if viaGracePeriod {
		var cancel context.CancelFunc
		stopCtx, cancel = context.WithTimeout(stopCtx, 30*time.Second)
		defer cancel()
	}

	if gracefulExitFunc != nil {
		if viaGracePeriod {
			// gracefulExitFunc's StdCopy on a hijacked exec-attach doesn't observe
			// ctx cancellation; run it async so ContainerStop below can terminate
			// the container and close the pipe.
			go func() { _ = gracefulExitFunc(stopCtx, containerID) }()
		} else {
			_ = gracefulExitFunc(stopCtx, containerID)
		}
	}

	return d.retryWait(stopCtx, containerID, func() {
		_ = d.client.ContainerStop(stopCtx, containerID, client.ContainerStopOptions{Timeout: timeout})
	})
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

// logStopKillDuration records how long a StopKillWait invocation took,
// with structured fields for the container ID and whether the grace-period
// fallback path was used. Operators can filter or aggregate on these to
// detect daemon-side degradation.
func logStopKillDuration(start time.Time, containerID string, viaGracePeriod bool) {
	logrus.WithFields(logrus.Fields{
		"container_id":     containerID,
		fields.DurationS:   time.Since(start).Seconds(),
		"via_grace_period": viaGracePeriod,
	}).Debug("Container stop-kill wait completed")
}
