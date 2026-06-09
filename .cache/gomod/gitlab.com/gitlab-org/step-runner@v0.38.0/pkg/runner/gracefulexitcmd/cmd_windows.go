//go:build windows

package gracefulexitcmd

import (
	"context"
	"fmt"
	"os/exec"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"
)

func createJobObject() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, fmt.Errorf("create job object: %w", err)
	}

	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
			LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
		},
	}

	_, err = windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	)
	if err != nil {
		_ = windows.CloseHandle(job)
		return 0, fmt.Errorf("set job object info: %w", err)
	}

	return job, nil
}

// Cmd wraps exec.Cmd with graceful process termination via CTRL_BREAK_EVENT and Windows job objects.
type Cmd struct {
	*exec.Cmd
	ctx context.Context
}

func New(ctx context.Context, waitDelay time.Duration, name string, arg ...string) *Cmd {
	cmd := exec.CommandContext(ctx, name, arg...)
	cmd.WaitDelay = waitDelay
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(cmd.Process.Pid))
	}
	return &Cmd{Cmd: cmd, ctx: ctx}
}

func (c *Cmd) Run() error {
	if err := c.Start(); err != nil {
		return err
	}

	// Create a Job Object and assign the process to it so all descendants
	// are tracked and killed when the handle is closed.
	//
	// There is a small window between Start() and AssignProcessToJobObject
	// where the child can spawn grandchildren that won't be tracked by the job.
	// Fixing this requires starting the process suspended (CREATE_SUSPENDED),
	// which exec.Cmd does not expose.
	//
	// AssignProcessToJobObject will fail if the parent process is already
	// inside a non-nested job object (Windows < 8). On Windows 8+ nested jobs
	// are supported so this is generally safe in modern CI environments.
	if jobHandle, err := createJobObject(); err != nil {
		log.Debug(c.ctx, "failed to create job handle: ", err.Error())
	} else {
		defer windows.CloseHandle(jobHandle)

		if procHandle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(c.Process.Pid)); err != nil {
			log.Debug(c.ctx, "failed to open process handle: ", err.Error())
		} else {
			if err := windows.AssignProcessToJobObject(jobHandle, procHandle); err != nil {
				log.Debug(c.ctx, "failed to assign process to job object: ", err.Error())
			}
			_ = windows.CloseHandle(procHandle)
		}
	}

	return c.Wait()
}
