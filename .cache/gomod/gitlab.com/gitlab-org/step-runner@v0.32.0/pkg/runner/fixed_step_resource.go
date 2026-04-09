package runner

import (
	"context"

	"gitlab.com/gitlab-org/step-runner/pkg/internal/expression"
)

type FixedStepResource struct {
	funcDesc *FunctionDescriptor
}

func NewFixedStepResource(funcDesc *FunctionDescriptor) *FixedStepResource {
	return &FixedStepResource{funcDesc: funcDesc}
}

func (sr *FixedStepResource) Fetch(_ context.Context, _ *expression.InterpolationContext) (*FunctionDescriptor, error) {
	return sr.funcDesc, nil
}
