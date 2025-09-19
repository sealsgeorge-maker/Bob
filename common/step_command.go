package common

import (
	"bytes"
	"io"

	"gitlab.com/gitlab-org/step-runner/pkg/api/client"
)

type RunCommand interface {
	InputReader() io.Reader
	BuildStage() BuildStage
	Describe() string
}

type StepCommand struct {
	Stage      BuildStage
	Request    *client.RunRequest
	Predefined bool
}

func (cmd StepCommand) InputReader() io.Reader {
	return bytes.NewReader(nil)
}

func (cmd StepCommand) BuildStage() BuildStage {
	return cmd.Stage
}

func (cmd StepCommand) Describe() string {
	return "step"
}
