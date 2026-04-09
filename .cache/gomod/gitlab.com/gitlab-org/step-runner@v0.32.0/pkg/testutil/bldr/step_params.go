package bldr

import (
	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
)

type StepParamsBuilder struct {
	inputs map[string]*structpb.Value
	env    *runner.Environment
}

func StepParams() *StepParamsBuilder {
	return &StepParamsBuilder{
		inputs: make(map[string]*structpb.Value),
		env:    runner.NewEmptyEnvironment(),
	}
}

func (bldr *StepParamsBuilder) Build() *runner.StepParams {
	return runner.NewStepParams(bldr.inputs, bldr.env)
}
