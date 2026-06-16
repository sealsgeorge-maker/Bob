//go:build !windows

package env

import (
	"context"
	"time"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/gracefulexitcmd"
)

// watchAndKill is a no-op on non-Windows platforms. On Unix, gracefulexitcmd
// sends SIGTERM and the process group is killed after Wait() returns, so there
// is no risk of Wait() blocking indefinitely.
func watchAndKill(_ context.Context, _ *gracefulexitcmd.Cmd, _ time.Duration) func() {
	return func() {}
}
