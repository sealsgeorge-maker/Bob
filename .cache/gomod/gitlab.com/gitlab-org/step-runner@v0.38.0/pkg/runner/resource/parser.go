package resource

import (
	"fmt"
	"path/filepath"
	"strings"

	"gitlab.com/gitlab-org/step-runner/pkg/cache/git"
	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"
	"gitlab.com/gitlab-org/step-runner/proto"
)

// Parser converts a step reference into the StepResource capable of loading it.
type Parser struct {
	gitFetcher     *git.GitFetcher
	stepFuncFinder runner.StepFuncFinder
	ociClient      *oci.Client
}

func NewParser(gitFetcher *git.GitFetcher, stepFuncFinder runner.StepFuncFinder, ociClient *oci.Client) *Parser {
	return &Parser{
		gitFetcher:     gitFetcher,
		stepFuncFinder: stepFuncFinder,
		ociClient:      ociClient,
	}
}

func (p *Parser) Parse(workDir string, stepRef *proto.Step_Reference) (runner.StepResource, error) {
	switch stepRef.Protocol {
	case proto.StepReferenceProtocol_local:
		stepPath := p.stepPath(stepRef)
		return NewFile(workDir, stepPath, stepRef.Filename), nil

	case proto.StepReferenceProtocol_git:
		stepPath := p.stepPath(stepRef)
		return NewGit(p.gitFetcher, stepRef.Url, stepRef.Version, stepPath, stepRef.Filename), nil

	case proto.StepReferenceProtocol_oci:
		stepPath := p.stepPath(stepRef)
		return NewOCI(p.ociClient, stepRef.Registry, stepRef.Repository, stepRef.Tag, stepPath, stepRef.Filename), nil

	case proto.StepReferenceProtocol_dynamic:
		return NewDynamic(p, workDir, stepRef.Url), nil

	case proto.StepReferenceProtocol_spec_def:
		stepPath := p.stepPath(stepRef)
		return NewFixed(runner.NewFunctionDescriptor(stepRef.SpecDef.Spec, stepRef.SpecDef.Definition, stepPath)), nil

	case proto.StepReferenceProtocol_function:
		// Function names are logical identifiers, not filesystem paths.
		// Use forward slashes regardless of OS to maintain consistent naming.
		funcName := p.functionName(stepRef)
		return NewFunction(funcName, p.stepFuncFinder), nil
	}

	return nil, fmt.Errorf("unknown function reference protocol: %s", stepRef.Protocol)
}

func (p *Parser) stepPath(stepRef *proto.Step_Reference) string {
	if val, ok := stepRef.StepPath.(*proto.Step_Reference_PathExp); ok {
		return val.PathExp
	}

	if val, ok := stepRef.StepPath.(*proto.Step_Reference_Paths); ok {
		return filepath.Join(val.Paths.Parts...)
	}

	// nolint:staticcheck // SA1019
	return filepath.Join(stepRef.Path...)
}

// functionName extracts the function name from a step reference.
// Unlike stepPath, it preserves forward slashes since function names
// are logical identifiers, not filesystem paths.
func (p *Parser) functionName(stepRef *proto.Step_Reference) string {
	if val, ok := stepRef.StepPath.(*proto.Step_Reference_PathExp); ok {
		return val.PathExp
	}

	if val, ok := stepRef.StepPath.(*proto.Step_Reference_Paths); ok {
		// Join with forward slash to preserve cross-platform function names
		return strings.Join(val.Paths.Parts, "/")
	}

	// nolint:staticcheck // SA1019
	return strings.Join(stepRef.Path, "/")
}
