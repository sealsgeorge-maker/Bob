package resource

import (
	"context"

	"gitlab.com/gitlab-org/step-runner/pkg/internal/expression"
	"gitlab.com/gitlab-org/step-runner/pkg/runner"
)

// Fixed is a StepResource that returns a pre-supplied FunctionDescriptor.
type Fixed struct {
	funcDesc *runner.FunctionDescriptor
}

func NewFixed(funcDesc *runner.FunctionDescriptor) *Fixed {
	return &Fixed{funcDesc: funcDesc}
}

func (sr *Fixed) Fetch(_ context.Context, _ *expression.InterpolationContext) (*runner.FunctionDescriptor, error) {
	return sr.funcDesc, nil
}
