package runner

import (
	"fmt"

	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/proto"
)

type StepParser interface {
	Parse(*GlobalContext, *FunctionDescriptor, *StepParams, StepReference) (Step, error)
}

type Parser struct {
	stepResParser  *StepResourceParser
	stepFuncFinder StepFuncFinder
}

func NewParser(stepResParser *StepResourceParser, stepFuncFinder StepFuncFinder) *Parser {
	return &Parser{
		stepResParser:  stepResParser,
		stepFuncFinder: stepFuncFinder,
	}
}

func (p *Parser) Parse(globalCtx *GlobalContext, funcDesc *FunctionDescriptor, params *StepParams, loadedFrom StepReference) (Step, error) {
	if err := p.validateInputs(funcDesc.SpecInputs(), params.Inputs); err != nil {
		return nil, fmt.Errorf("failed to parse spec definition: %w", err)
	}

	step, err := p.parseStepType(globalCtx, funcDesc, params, loadedFrom)
	if err != nil {
		return nil, fmt.Errorf("failed to parse spec definition: %w", err)
	}

	return step, nil
}

func (p *Parser) parseStepType(globalCtx *GlobalContext, funcDesc *FunctionDescriptor, params *StepParams, loadedFrom StepReference) (Step, error) {
	switch {
	case funcDesc.IsTypeFunction():
		return NewStepFunction(loadedFrom, params, funcDesc, p.stepFuncFinder), nil
	case funcDesc.IsTypeExec():
		return NewExecutableStep(loadedFrom, params, funcDesc), nil
	case funcDesc.IsTypeSteps():
		var steps []Step

		for _, stepReference := range funcDesc.Steps() {
			stepResource, err := p.stepResParser.Parse(funcDesc.Dir(), stepReference.Step)
			if err != nil {
				return nil, err
			}

			steps = append(steps, NewLazilyLoadedStep(globalCtx, p, stepReference, stepResource))
		}

		return NewSequenceOfSteps(loadedFrom, params, funcDesc, steps...), nil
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
