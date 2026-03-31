//go:build aix || android || darwin || dragonfly || freebsd || hurd || illumos || linux || netbsd || openbsd || solaris || zos

package env

import (
	"os/exec"
	"syscall"
	"time"
)

// prepareCmd configures cmd to place the child in its own process group and
// kill the entire group when the context expires. This ensures that subshells
// spawned by the bash script template (`: | (eval ...)`) are also terminated
// and do not hold stdout/stderr pipe write-ends open, which would cause
// cmd.Wait() to block indefinitely after the context deadline fires.
//
// WaitDelay acts as a safety net: if orphaned processes somehow still hold the
// pipes open after the group kill, cmd.Wait() gives up after this duration.
func prepareCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		// Negative PID sends the signal to every process in the group.
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		if err == syscall.ESRCH {
			return nil
		}
		return err
	}
	cmd.WaitDelay = 5 * time.Second
}
