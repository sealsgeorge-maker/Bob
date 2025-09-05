package helpers

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/urfave/cli"
	"gitlab.com/gitlab-org/gitlab-runner/common"
)

const (
	gchEnvVar   = "CI_JOB_TOKEN"
	gchUserName = "gitlab-ci-token"
)

type GitCredHelper struct {
	Stdout    io.Writer
	EnvGetter func(string) string
}

func (gch GitCredHelper) Execute(ctx *cli.Context) {
	// possible args: get, store, erase
	if !strings.EqualFold(ctx.Args().First(), "get") {
		return
	}

	if gch.EnvGetter == nil {
		gch.EnvGetter = os.Getenv
	}
	if gch.Stdout == nil {
		gch.Stdout = os.Stdout
	}

	jobToken := gch.EnvGetter(gchEnvVar)

	fmt.Fprintf(gch.Stdout, "username=%s\npassword=%s\n", gchUserName, jobToken)
}

func init() {
	common.RegisterCommand(
		"git-cred-helper",
		fmt.Sprintf("run as a git credential helper to provide auth via %s (internal)", gchEnvVar),
		GitCredHelper{
			Stdout:    os.Stdout,
			EnvGetter: os.Getenv,
		},
	)
}
