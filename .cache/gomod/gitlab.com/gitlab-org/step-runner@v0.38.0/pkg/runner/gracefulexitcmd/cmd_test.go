package gracefulexitcmd_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	gracefulexit "gitlab.com/gitlab-org/step-runner/pkg/runner/gracefulexitcmd"
)

var sleepTestBin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "sleeptest-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to create temp dir: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	bin := filepath.Join(dir, "sleeptest")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}

	if out, err := exec.Command("go", "build", "-o", bin, "./testdata/sleeptest").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "failed to build sleeptest: %v\n%s\n", err, out)
		os.Exit(1)
	}
	sleepTestBin = bin

	os.Exit(m.Run())
}

func TestRun(t *testing.T) {
	waitForMarker := func(t *testing.T, path string) {
		t.Helper()
		require.Eventually(t, func() bool {
			_, err := os.Stat(path)
			return err == nil
		}, 10*time.Second, 10*time.Millisecond, "marker file never appeared at %s", path)
	}

	readPID := func(t *testing.T, path string) int {
		t.Helper()
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
		require.NoError(t, err)
		return pid
	}

	processAlive := func(pid int) bool {
		if runtime.GOOS == "windows" {
			out, err := exec.Command("tasklist", "/FI", "PID eq "+strconv.Itoa(pid), "/NH").Output()
			if err != nil {
				return false
			}
			return strings.Contains(string(out), strconv.Itoa(pid))
		}
		// On Linux, kill(pid, 0) succeeds for zombie processes (exited but not yet
		// reaped). Read /proc/<pid>/status to distinguish zombies from live processes.
		// Zombies are effectively terminated — they are not running and hold no
		// resources — so we treat them as not alive.
		if runtime.GOOS == "linux" {
			data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
			if err != nil {
				return false // process does not exist
			}
			for line := range strings.SplitSeq(string(data), "\n") {
				if strings.HasPrefix(line, "State:") {
					return !strings.Contains(line, "Z")
				}
			}
			return true
		}
		p, err := os.FindProcess(pid)
		if err != nil {
			return false
		}
		return p.Signal(syscall.Signal(0)) == nil
	}

	t.Run("process handles signal and exits promptly", func(t *testing.T) {
		marker := filepath.Join(t.TempDir(), "started")

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go func() {
			waitForMarker(t, marker)
			cancel()
		}()

		cmd := gracefulexit.New(ctx, time.Second*5, sleepTestBin, "--mode=handle", "--marker="+marker)
		// redirect the subprocess's output to stdout/err for visibility
		cmd.Stderr = os.Stderr
		cmd.Stdout = os.Stdout

		start := time.Now()
		err := cmd.Run()
		elapsed := time.Since(start)

		require.Error(t, err)
		require.Less(t, elapsed, 5*time.Second, "process should exit promptly after signal")
		require.Equal(t, 0, cmd.ProcessState.ExitCode())
	})

	t.Run("process ignores signal and is force killed after wait delay", func(t *testing.T) {
		marker := filepath.Join(t.TempDir(), "started")

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go func() {
			waitForMarker(t, marker)
			cancel()
		}()

		cmd := gracefulexit.New(ctx, time.Second*2, sleepTestBin, "--mode=ignore", "--marker="+marker)
		// redirect the subprocess's output to stdout/err for visibility
		cmd.Stderr = os.Stderr
		cmd.Stdout = os.Stdout

		start := time.Now()
		err := cmd.Run()
		elapsed := time.Since(start)

		require.Error(t, err)
		require.Greater(t, elapsed, 2*time.Second, "should wait for WaitDelay before killing")
		require.Less(t, elapsed, 5*time.Second, "should not hang beyond WaitDelay")

		expectedExitCode := -1
		if runtime.GOOS == "windows" {
			expectedExitCode = 1
		}
		require.Equal(t, expectedExitCode, cmd.ProcessState.ExitCode())
	})

	t.Run("child processes are terminated with parent", func(t *testing.T) {
		parentMarker := filepath.Join(t.TempDir(), "parent-started")
		childMarker := filepath.Join(t.TempDir(), "child-started")

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go func() {
			waitForMarker(t, parentMarker)
			waitForMarker(t, childMarker)
			cancel()
		}()

		cmd := gracefulexit.New(ctx, time.Second*5, sleepTestBin, "--mode=handle", "--marker="+parentMarker, "--child-marker="+childMarker)
		// redirect the subprocess's output to stdout/err for visibility
		cmd.Stderr = os.Stderr
		cmd.Stdout = os.Stdout

		err := cmd.Run()
		require.Error(t, err)

		childPID := readPID(t, childMarker)

		require.Eventually(t, func() bool {
			return !processAlive(childPID)
		}, 5*time.Second, 100*time.Millisecond, "child process %d should have been killed", childPID)
	})
}
