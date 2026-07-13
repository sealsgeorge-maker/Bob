//go:build windows

package env

import (
	"context"
	"time"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/gracefulexitcmd"
)

// watchAndKill starts a goroutine that monitors ctx and explicitly kills cmd's
// process when the context is done. This is necessary on Windows when
// WaitDelay is zero: Go's exec.Cmd.Wait() sends CTRL_BREAK_EVENT via the
// Cancel hook but does not force-kill the process unless WaitDelay > 0, so
// Wait() blocks in WaitForSingleObject indefinitely if the process ignores the
// signal.
//
// When WaitDelay > 0, exec.Cmd's own watchCtx goroutine handles the kill after
// the delay, so we skip the extra goroutine to avoid racing with it.
//
// The returned stop function must be called (e.g. via defer) after cmd.Run()
// returns to release the goroutine.
func watchAndKill(ctx context.Context, cmd *gracefulexitcmd.Cmd, waitDelay time.Duration) func() {
	if waitDelay != 0 {
		// exec.Cmd's WaitDelay mechanism will handle the kill; nothing to do.
		return func() {}
	}

	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			// Give CTRL_BREAK_EVENT a brief window to be delivered before
			// force-killing. The Cancel hook in gracefulexitcmd.New fires
			// synchronously when the context is cancelled (via exec.Cmd's
			// watchCtx goroutine), so by the time we reach here the signal
			// has already been sent. A short sleep lets cooperative processes
			// exit cleanly before we resort to Kill.
			time.Sleep(50 * time.Millisecond)
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		case <-done:
		}
	}()
	return func() { close(done) }
}
