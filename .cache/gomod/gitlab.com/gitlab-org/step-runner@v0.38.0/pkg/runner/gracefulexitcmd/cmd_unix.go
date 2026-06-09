//go:build !windows

package gracefulexitcmd

import (
	"context"
	"os/exec"
	"syscall"
	"time"
)

// Cmd wraps exec.Cmd with graceful process termination via SIGTERM.
type Cmd struct {
	*exec.Cmd
}

func New(ctx context.Context, waitDelay time.Duration, name string, arg ...string) *Cmd {
	cmd := exec.CommandContext(ctx, name, arg...)
	cmd.WaitDelay = waitDelay
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		if err == syscall.ESRCH {
			return nil
		}
		return err
	}
	return &Cmd{cmd}
}

func (c *Cmd) Run() error {
	if err := c.Start(); err != nil {
		return err
	}

	err := c.Wait()

	// Kill the entire process group to clean up any surviving descendants.
	if c.Process != nil {
		_ = syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
	}
	return err
}
