package runner

import (
	"context"
	"fmt"

	"gitlab.com/gitlab-org/step-runner/pkg/internal/expression"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"
	"gitlab.com/gitlab-org/step-runner/proto"
)

// FunctionStepResource knows how to load a step from the known registered step functions
type FunctionStepResource struct {
	functionName     string
	findStepFunction StepFuncFinder
}

func NewFunctionStepResource(functionName string, findStepFunction StepFuncFinder) *FunctionStepResource {
	return &FunctionStepResource{
		functionName:     functionName,
		findStepFunction: findStepFunction,
	}
}

func (r *FunctionStepResource) Fetch(ctx context.Context, _ *expression.InterpolationContext) (*FunctionDescriptor, error) {
	log.Debug(ctx, "fetching function using built-in", "ref", r.functionName)

	spec, _, err := r.findStepFunction(r.functionName)
	if err != nil {
		return nil, fmt.Errorf("fetching func: %w", err)
	}

	// the function is not serializable, and therefore cannot be represented in the SpecDef
	// the StepFunction.Run will load the function again based on the function name stored in the delegate field.
	return &FunctionDescriptor{
		spec: spec,
		definition: &proto.Definition{
			Type:     proto.DefinitionType_function_def,
			Delegate: r.functionName,
		},
	}, nil
}
