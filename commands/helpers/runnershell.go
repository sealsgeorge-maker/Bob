package helpers

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/sirupsen/logrus"
	"github.com/urfave/cli"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/shells/runnershell"
)

type RunnerShellCommand struct {
}

func (c *RunnerShellCommand) Execute(cliContext *cli.Context) {
	var script runnershell.Script

	var in io.Reader

	filepath := cliContext.Args().First()
	if filepath == "" {
		in = os.Stdin
	} else {
		f, err := os.Open(filepath)
		if err != nil {
			logrus.Fatalf("Error opening file: %v", err)
		}
		defer f.Close()
		in = f
	}

	if err := json.NewDecoder(in).Decode(&script); err != nil {
		logrus.Fatalf("Error decoding actions: %v", err)
	}

	dst := common.JobVariables(script.Variables).Get("RUNNER_TEMP_PROJECT_DIR")
	if dst != "" {
		src, _ := os.Executable()
		if err := bootstrap(dst, src); err != nil {
			logrus.Fatalln(err)
		}
	}

	err := script.Execute(runnershell.Options{
		Env:          os.Environ(),
		ShellCommand: script.ShellCommand,
		Trace:        script.Trace,
	})
	if err != nil {
		logrus.Fatalln(err)
	}
}

func bootstrap(dst, src string) error {
	os.MkdirAll(dst, 0o777)

	_, err := os.Stat(filepath.Join(dst, "gitlab-runner-helper"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	fsrc, err := os.Open(src)
	if err != nil {
		return err
	}
	defer fsrc.Close()

	fdst, err := os.CreateTemp(dst, "")
	if err != nil {
		return err
	}
	defer os.RemoveAll(fdst.Name())
	defer fdst.Close()

	if _, err := io.Copy(fdst, fsrc); err != nil {
		return err
	}

	if err := fdst.Close(); err != nil {
		return err
	}

	if err := os.Rename(fdst.Name(), filepath.Join(dst, "gitlab-runner-helper")); err != nil {
		return err
	}

	if err := os.Chmod(filepath.Join(dst, "gitlab-runner-helper"), 0o777); err != nil {
		return err
	}

	return nil
}

func init() {
	common.RegisterCommand2(
		"runnershell",
		"execute internal commands (internal)",
		&RunnerShellCommand{},
	)
}
