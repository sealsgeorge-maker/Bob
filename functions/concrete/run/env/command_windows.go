//go:build windows

package env

import "os/exec"

// configureProcessGroup is a no-op on Windows; POSIX process groups do not
// apply and we rely on the default cmd.Cancel (TerminateProcess) behavior.
func configureProcessGroup(cmd *exec.Cmd) {}
