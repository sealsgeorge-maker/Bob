package runner

import (
	"context"
	"fmt"

	"gitlab.com/gitlab-org/step-runner/pkg/internal/expression"
	"gitlab.com/gitlab-org/step-runner/proto"
	"gitlab.com/gitlab-org/step-runner/schema/v1"
)

type stepResourceParser interface {
	Parse(workDir string, stepRef *proto.Step_Reference) (StepResource, error)
}

// DynamicStepResource knows how to convert an expression into a step resource
type DynamicStepResource struct {
	parser   stepResourceParser
	workDir  string
	shortRef string
}

func NewDynamicStepResource(parser stepResourceParser, workDir, shortRef string) *DynamicStepResource {
	return &DynamicStepResource{
		parser:   parser,
		workDir:  workDir,
		shortRef: shortRef,
	}
}

func (sr *DynamicStepResource) Fetch(ctx context.Context, view *expression.InterpolationContext) (*FunctionDescriptor, error) {
	shortRef, err := expression.ExpandString(view, sr.shortRef)
	if err != nil {
		return nil, fmt.Errorf("fetching func: interpolating reference: %w", err)
	}

	stepRef, err := schema.CompileShortRef(shortRef)
	if err != nil {
		return nil, fmt.Errorf("fetching func: compiling func reference: %w", err)
	}

	stepRsc, err := sr.parser.Parse(sr.workDir, stepRef)
	if err != nil {
		return nil, fmt.Errorf("fetching func: %w", err)
	}

	return stepRsc.Fetch(ctx, view)
}
