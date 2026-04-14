package runner

import (
	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/proto"
)

// StepParams is the inputs and environment passed to a function in a step
// In the following example, step params is the inputs{a: b} and env{c: d}
// run:
//   - name: my_func
//     func: gitlab.com/funcs/my_func
//     inputs: {a: b}
//     env: {c: d}
type StepParams struct {
	Inputs map[string]*structpb.Value
	Env    *Environment
}

func NewEmptyStepParams() *StepParams {
	return NewStepParams(make(map[string]*structpb.Value), NewEmptyEnvironment())
}

func NewStepParams(inputs map[string]*structpb.Value, env *Environment) *StepParams {
	return &StepParams{
		Inputs: inputs,
		Env:    env,
	}
}

func (p *StepParams) InputsWithDefault(specInputs map[string]*proto.Spec_Content_Input) map[string]*structpb.Value {
	newInputs := make(map[string]*structpb.Value)

	for key, value := range specInputs {
		if p.Inputs[key] != nil {
			newInputs[key] = p.Inputs[key]
		} else {
			newInputs[key] = value.Default
		}
	}

	return newInputs
}
