//go:build aix || android || darwin || dragonfly || freebsd || hurd || illumos || linux || netbsd || openbsd || solaris || zos

package env

import (
	"os/exec"
	"syscall"
	"time"
)

// prepareCmd places the child in its own process group and kills the entire
// group when the context expires. This ensures that the subshell spawned by
// the bash script template (`: | (eval ...)`) is also terminated and does not
// hold stdout/stderr pipe write-ends open, which would cause cmd.Wait() to
// block indefinitely after the context deadline fires.
//
// SIGTERM is used so the shell's trap handler runs and produces the expected
// "Terminated" / exit-143 output. WaitDelay acts as a safety net: if any
// process in the group still holds the pipes open after the signal, cmd.Wait()
// gives up after this duration.
func prepareCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		// Negative PID sends the signal to every process in the group.
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		if err == syscall.ESRCH {
			// Process group already gone — not an error.
			return nil
		}
		return err
	}
	cmd.WaitDelay = 5 * time.Second
}
