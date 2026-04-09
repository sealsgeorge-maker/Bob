package runner

import (
	"fmt"
	"path/filepath"
	"strings"

	"gitlab.com/gitlab-org/step-runner/pkg/cache/git"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"
	"gitlab.com/gitlab-org/step-runner/proto"
)

type StepResourceParser struct {
	gitFetcher     *git.GitFetcher
	stepFuncFinder StepFuncFinder
	ociClient      *oci.Client
}

func NewStepResourceParser(gitFetcher *git.GitFetcher, stepFuncFinder StepFuncFinder, ociClient *oci.Client) *StepResourceParser {
	return &StepResourceParser{
		gitFetcher:     gitFetcher,
		stepFuncFinder: stepFuncFinder,
		ociClient:      ociClient,
	}
}

func (p *StepResourceParser) Parse(workDir string, stepRef *proto.Step_Reference) (StepResource, error) {
	switch stepRef.Protocol {
	case proto.StepReferenceProtocol_local:
		stepPath := p.stepPath(stepRef)
		return NewFileSystemStepResource(workDir, stepPath, stepRef.Filename), nil

	case proto.StepReferenceProtocol_git:
		stepPath := p.stepPath(stepRef)
		return NewGitStepResource(p.gitFetcher, stepRef.Url, stepRef.Version, stepPath, stepRef.Filename), nil

	case proto.StepReferenceProtocol_oci:
		stepPath := p.stepPath(stepRef)
		return NewOCIStepResource(p.ociClient, stepRef.Registry, stepRef.Repository, stepRef.Tag, stepPath, stepRef.Filename), nil

	case proto.StepReferenceProtocol_dynamic:
		return NewDynamicStepResource(p, workDir, stepRef.Url), nil

	case proto.StepReferenceProtocol_spec_def:
		stepPath := p.stepPath(stepRef)
		return NewFixedStepResource(NewFunctionDescriptor(stepRef.SpecDef.Spec, stepRef.SpecDef.Definition, stepPath)), nil

	case proto.StepReferenceProtocol_function:
		// Function names are logical identifiers, not filesystem paths.
		// Use forward slashes regardless of OS to maintain consistent naming.
		funcName := p.functionName(stepRef)
		return NewFunctionStepResource(funcName, p.stepFuncFinder), nil
	}

	return nil, fmt.Errorf("unknown function reference protocol: %s", stepRef.Protocol)
}

func (p *StepResourceParser) stepPath(stepRef *proto.Step_Reference) string {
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
func (p *StepResourceParser) functionName(stepRef *proto.Step_Reference) string {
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
