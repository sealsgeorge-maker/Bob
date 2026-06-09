package function

import (
	ctx "context"
	"fmt"

	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/internal/expression"
	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"
	"gitlab.com/gitlab-org/step-runner/proto"
)

// Step resolves a function reference at runtime and delegates execution to the loaded function.
type Step struct {
	globalCtx     *runner.GlobalContext
	parser        runner.StepParser
	stepReference *proto.Step
	stepResource  runner.StepResource
}

func NewStep(globalCtx *runner.GlobalContext, parser runner.StepParser, stepReference *proto.Step, stepResource runner.StepResource) *Step {
	return &Step{
		globalCtx:     globalCtx,
		parser:        parser,
		stepReference: stepReference,
		stepResource:  stepResource,
	}
}

func (s *Step) Describe() string {
	return fmt.Sprintf("step %q", s.stepReference.Name)
}

// Run fetches a step definition, parses the step, and executes it.
// The step reference inputs and environment are expanded.
// The current environment is cloned into params in preparation for a recursive call to Run.
func (s *Step) Run(ctx ctx.Context, parentStepsCtx *runner.StepsContext) (*proto.StepResult, error) {
	step, params, subStepSpecDefinition, err := s.loadStep(ctx, parentStepsCtx)

	if err != nil {
		return nil, fmt.Errorf("%s: %w", s.Describe(), err)
	}

	inputs := params.InputsWithDefault(subStepSpecDefinition.SpecInputs())
	stepsCtx, err := runner.NewStepsContext(s.globalCtx, subStepSpecDefinition.Dir(), inputs, params.Env)

	if err != nil {
		return nil, fmt.Errorf("%s: %w", s.Describe(), err)
	}

	defer stepsCtx.Cleanup()

	result, err := step.Run(ctx, stepsCtx)

	if err != nil {
		return result, fmt.Errorf("%s: %w", s.Describe(), err)
	}

	return result, nil
}

func (s *Step) loadStep(ctx ctx.Context, stepsCtx *runner.StepsContext) (runner.Function, *runner.StepParams, *runner.FunctionDescriptor, error) {
	log.DebugNotice(ctx, "Fetching step", "name", s.stepReference.Name)

	specDef, err := s.stepResource.Fetch(ctx, stepsCtx.View())
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to load: %w", err)
	}

	inputs, err := buildInputVars(s.stepReference, specDef)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to load: %w", err)
	}

	for name, v := range inputs {
		res, err := expression.Expand(stepsCtx.View(), v)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("failed to load: expand input %q: %w", name, err)
		}

		inputs[name] = res
	}

	env := map[string]string{}

	for k, v := range s.stepReference.Env {
		res, err := expression.ExpandString(stepsCtx.View(), v)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("failed to load: env %q: %w", k, err)
		}

		env[k] = res
	}

	params := runner.NewStepParams(inputs, stepsCtx.EnvWithLexicalScope(env))

	step, err := s.parser.Parse(stepsCtx.GlobalCtx(), specDef, params, runner.NewNamedStepReference(s.stepReference.Name, s.stepReference.Step))
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to load: %w", err)
	}

	return step, params, specDef, nil
}

func buildInputVars(stepReference *proto.Step, funcDesc *runner.FunctionDescriptor) (map[string]*structpb.Value, error) {
	inputs := make(map[string]*structpb.Value)

	for name, val := range stepReference.Inputs {
		_, ok := funcDesc.SpecInputWithName(name)

		if !ok {
			return inputs, fmt.Errorf("function does not accept input with name %q", name)
		}

		inputs[name] = val
	}

	return inputs, nil
}
