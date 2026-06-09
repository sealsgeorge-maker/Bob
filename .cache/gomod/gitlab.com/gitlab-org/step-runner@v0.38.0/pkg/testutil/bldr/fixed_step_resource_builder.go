package bldr

import (
	ctx "context"

	"gitlab.com/gitlab-org/step-runner/pkg/internal/expression"
	"gitlab.com/gitlab-org/step-runner/pkg/runner"
)

type FixedStepResourceBuilder struct {
	funcDesc *runner.FunctionDescriptor
}

func StepResource() *FixedStepResourceBuilder {
	return &FixedStepResourceBuilder{
		funcDesc: FunctionDescriptor().Build(),
	}
}

func (bldr *FixedStepResourceBuilder) WithFunctionDesc(funcDesc *runner.FunctionDescriptor) *FixedStepResourceBuilder {
	bldr.funcDesc = funcDesc
	return bldr
}

func (bldr *FixedStepResourceBuilder) Build() runner.StepResource {
	return &FixedStepResource{funcDesc: bldr.funcDesc}
}

type FixedStepResource struct {
	funcDesc *runner.FunctionDescriptor
}

func (sr *FixedStepResource) Fetch(ctx ctx.Context, view *expression.InterpolationContext) (*runner.FunctionDescriptor, error) {
	return sr.funcDesc, nil
}
