package resource

import (
	"context"
	"fmt"

	"gitlab.com/gitlab-org/step-runner/pkg/internal/expression"
	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/proto"
	"gitlab.com/gitlab-org/step-runner/schema/v1"
)

// parser is the internal contract Dynamic uses to resolve a step reference, avoiding a concrete dependency on the factory.
type parser interface {
	Parse(workDir string, stepRef *proto.Step_Reference) (runner.StepResource, error)
}

// Dynamic knows how to convert an expression into a step resource
type Dynamic struct {
	parser   parser
	workDir  string
	shortRef string
}

func NewDynamic(parser parser, workDir, shortRef string) *Dynamic {
	return &Dynamic{
		parser:   parser,
		workDir:  workDir,
		shortRef: shortRef,
	}
}

func (sr *Dynamic) Fetch(ctx context.Context, view *expression.InterpolationContext) (*runner.FunctionDescriptor, error) {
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
