package resource

import (
	"context"
	"fmt"

	"gitlab.com/gitlab-org/step-runner/pkg/internal/expression"
	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"
	"gitlab.com/gitlab-org/step-runner/proto"
)

// Function knows how to load a step from the known registered step functions
type Function struct {
	functionName     string
	findStepFunction runner.StepFuncFinder
}

func NewFunction(functionName string, findStepFunction runner.StepFuncFinder) *Function {
	return &Function{
		functionName:     functionName,
		findStepFunction: findStepFunction,
	}
}

func (r *Function) Fetch(ctx context.Context, _ *expression.InterpolationContext) (*runner.FunctionDescriptor, error) {
	log.Debug(ctx, "fetching function using built-in", "ref", r.functionName)

	spec, _, err := r.findStepFunction(r.functionName)
	if err != nil {
		return nil, fmt.Errorf("fetching func: %w", err)
	}

	// the function is not serializable, and therefore cannot be represented in the SpecDef
	// the StepFunction.Run will load the function again based on the function name stored in the delegate field.
	return runner.NewFunctionDescriptor(spec, &proto.Definition{
		Type:     proto.DefinitionType_function_def,
		Delegate: r.functionName,
	}, ""), nil
}
