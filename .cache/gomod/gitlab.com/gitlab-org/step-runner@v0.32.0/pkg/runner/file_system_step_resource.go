package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"gitlab.com/gitlab-org/step-runner/pkg/internal/expression"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"
	"gitlab.com/gitlab-org/step-runner/schema/v1"
)

// FileSystemStepResource knows how to load a step from the file system using an absolute path
type FileSystemStepResource struct {
	workDir  string
	stepPath string
	filename string
}

func NewFileSystemStepResource(workDir string, stepPath, filename string) *FileSystemStepResource {
	return &FileSystemStepResource{
		workDir:  workDir,
		stepPath: stepPath,
		filename: filename,
	}
}

func (sr *FileSystemStepResource) Fetch(ctx context.Context, view *expression.InterpolationContext) (*FunctionDescriptor, error) {
	log.Debug(ctx, "fetching step from file system", "work_dir", sr.workDir, "func_path", sr.stepPath, "filename", sr.filename)

	stepDir, err := sr.stepDir(view)
	if err != nil {
		return nil, fmt.Errorf("fetching function from file: %w", err)
	}

	spec, step, err := sr.loadStep(ctx, filepath.Join(stepDir, sr.filename))
	if err != nil {
		return nil, fmt.Errorf("loading function: %w", err)
	}

	log.Debug(ctx, "compiling proto specification")
	protoSpec, err := spec.Compile()
	if err != nil {
		return nil, fmt.Errorf("compiling proto specification: %w", err)
	}

	log.Debug(ctx, "compiling proto definition")
	protoDef, err := step.Compile()
	if err != nil {
		return nil, fmt.Errorf("compiling proto definition: %w", err)
	}

	log.Debug(ctx, "fetched step from file system", "func_dir", stepDir)
	return NewFunctionDescriptor(protoSpec, protoDef, stepDir), nil
}

func (sr *FileSystemStepResource) stepDir(view *expression.InterpolationContext) (string, error) {
	stepPath, err := expression.ExpandString(view, sr.stepPath)
	if err != nil {
		return "", fmt.Errorf("expanding function path %q: %w", stepPath, err)
	}

	if filepath.IsAbs(stepPath) {
		return stepPath, nil
	}

	return filepath.Join(sr.workDir, stepPath), nil
}

func (sr *FileSystemStepResource) Describe() string {
	// Normalize paths to Unix-style for consistent API output
	workDir := filepath.ToSlash(sr.workDir)
	stepPath := filepath.ToSlash(sr.stepPath)
	return path.Join(workDir, stepPath, sr.filename)
}

func (sr *FileSystemStepResource) loadStep(ctx context.Context, path string) (*schema.Spec, *schema.Step, error) {
	log.Debug(ctx, "attempting to load func file", "path", path)

	spec, step, err := sr.loadStepFromFile(path)
	if err == nil {
		log.Debug(ctx, "successfully loaded func file")
		return spec, step, nil
	}

	// If func.yml doesn't exist, try step.yml as fallback
	if errors.Is(err, os.ErrNotExist) && strings.HasSuffix(path, "func.yml") {
		fallbackPath := path[:len(path)-len("func.yml")] + "step.yml"
		log.Debug(ctx, "func.yml not found, trying step.yml fallback", "path", fallbackPath)

		if spec, step, err := sr.loadStepFromFile(fallbackPath); err == nil {
			log.Debug(ctx, "successfully loaded func file")
			return spec, step, nil
		}
	}

	return nil, nil, err
}

func (sr *FileSystemStepResource) loadStepFromFile(path string) (*schema.Spec, *schema.Step, error) {
	yaml, err := os.ReadFile(path)
	if err == nil {
		return schema.ReadSteps(string(yaml))
	}

	return nil, nil, err
}
