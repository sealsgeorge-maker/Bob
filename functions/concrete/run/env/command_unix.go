//go:build !windows

package env

import (
	"os/exec"
	"syscall"
)

// configureProcessGroup puts the command in its own process group and wires
// cmd.Cancel to SIGTERM the whole group on context cancellation, matching the
// behaviour of the non-concrete shell executor (see helpers/process/killer_unix.go).
// cmd.WaitDelay (set by the caller) then escalates to SIGKILL if the process
// does not exit within the grace period. Signalling the group (rather than the
// direct child only) ensures orphaned descendants don't keep the inherited
// stdout/stderr pipes open and stall cmd.Run on pipe EOF.
func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		if err == syscall.ESRCH {
			return nil
		}
		return err
	}
}
