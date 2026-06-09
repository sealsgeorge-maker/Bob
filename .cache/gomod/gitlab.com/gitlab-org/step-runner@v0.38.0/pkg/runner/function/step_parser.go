package function

import (
	"fmt"

	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource"
	"gitlab.com/gitlab-org/step-runner/proto"
)

type Parser struct {
	resParser      *resource.Parser
	stepFuncFinder runner.StepFuncFinder
}

func NewParser(resParser *resource.Parser, stepFuncFinder runner.StepFuncFinder) *Parser {
	return &Parser{
		resParser:      resParser,
		stepFuncFinder: stepFuncFinder,
	}
}

func (p *Parser) Parse(globalCtx *runner.GlobalContext, funcDesc *runner.FunctionDescriptor, params *runner.StepParams, loadedFrom runner.StepReference) (runner.Function, error) {
	if err := p.validateInputs(funcDesc.SpecInputs(), params.Inputs); err != nil {
		return nil, fmt.Errorf("failed to parse spec definition: %w", err)
	}

	step, err := p.parseStepType(globalCtx, funcDesc, params, loadedFrom)
	if err != nil {
		return nil, fmt.Errorf("failed to parse spec definition: %w", err)
	}

	return step, nil
}

func (p *Parser) parseStepType(globalCtx *runner.GlobalContext, funcDesc *runner.FunctionDescriptor, params *runner.StepParams, loadedFrom runner.StepReference) (runner.Function, error) {
	switch {
	case funcDesc.IsTypeFunction():
		return NewBuiltin(loadedFrom, params, funcDesc, p.stepFuncFinder), nil
	case funcDesc.IsTypeExec():
		return NewExec(loadedFrom, params, funcDesc), nil
	case funcDesc.IsTypeSteps():
		var steps []runner.Function

		for _, stepReference := range funcDesc.Steps() {
			stepResource, err := p.resParser.Parse(funcDesc.Dir(), stepReference.Step)
			if err != nil {
				return nil, err
			}

			steps = append(steps, NewStep(globalCtx, p, stepReference, stepResource))
		}

		return NewSteps(loadedFrom, params, funcDesc, steps...), nil
	default:
		return nil, fmt.Errorf("unknown function definition type: %s", funcDesc.DescribeType())
	}
}

func (p *Parser) validateInputs(specInputs map[string]*proto.Spec_Content_Input, inputs map[string]*structpb.Value) error {
	for key, value := range specInputs {
		if inputs[key] == nil && value.Default == nil {
			return fmt.Errorf("input %q required, but not defined", key)
		}
	}

	return nil
}
