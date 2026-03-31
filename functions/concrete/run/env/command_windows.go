package env

import (
	"os/exec"
	"strconv"
	"syscall"
	"time"
)

// prepareCmd configures cmd to place the child in its own process group and
// kill the entire process tree when the context expires, mirroring the
// helpers/process Windows strategy. WaitDelay ensures cmd.Wait() does not
// block if orphaned processes still hold pipe descriptors after the kill.
func prepareCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP,
	}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return exec.Command("taskkill", "/F", "/T", "/PID",
			strconv.Itoa(cmd.Process.Pid)).Run()
	}
	cmd.WaitDelay = 5 * time.Second
}
