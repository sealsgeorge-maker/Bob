package shells

import (
	"io/ioutil"
	"os"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-ci-multi-runner/helpers"
)

func onShell(t *testing.T, name, command string, cmdArgs []string, writer ShellWriter) {
	t.Run(name, func(t *testing.T) {
		f, err := ioutil.TempFile("", name+"-test-script")
		defer func() {
			f.Close()
			os.Remove(f.Name())
		}()
		require.NoError(t, err)

		testTmpDir := writer.MkTmpDir(name + "-mkdir-test")
		writer.Cd(testTmpDir)
		writer.MkDir("test-path")
		writer.MkDir("test-path")
		writer.MkDir("test-path")
		script := writer.Finish(false)
		t.Log(script)

		_, err = f.WriteString(script)
		require.NoError(t, err)
		f.Close()

		cmdArgs = append(cmdArgs, f.Name())
		cmd := exec.Command(command, cmdArgs...)

		if helpers.SkipIntegrationTests(t, command) {
			t.Skip()
		}

		err = cmd.Run()
		assert.NoError(t, err)
	})
}

func TestMkDir(t *testing.T) {
	tmpDir, err := ioutil.TempDir("", "test-shell-script")
	defer func() {
		os.RemoveAll(tmpDir)
	}()
	require.NoError(t, err)

	onShell(t, "bash", "bash", []string{}, &BashWriter{TemporaryPath: tmpDir})
	onShell(t, "cmd", "cmd.exe", []string{"/Q", "/C"}, &CmdWriter{TemporaryPath: tmpDir})
	onShell(t, "powershell", "powershell.exe", []string{"-noprofile", "-noninteractive", "-executionpolicy", "Bypass", "-command"}, &PsWriter{TemporaryPath: tmpDir})
}
