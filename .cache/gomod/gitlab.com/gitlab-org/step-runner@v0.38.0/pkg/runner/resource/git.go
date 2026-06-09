package resource

import (
	"context"
	"fmt"

	"gitlab.com/gitlab-org/step-runner/pkg/cache/git"
	"gitlab.com/gitlab-org/step-runner/pkg/internal/expression"
	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"
)

// Git knows how to load a step from a Git repository
type Git struct {
	fetcher  *git.GitFetcher
	url      string
	stepDir  string
	version  string
	filename string
}

func NewGit(fetcher *git.GitFetcher, url string, version string, stepDir string, filename string) *Git {
	return &Git{
		fetcher:  fetcher,
		url:      url,
		version:  version,
		stepDir:  stepDir,
		filename: filename,
	}
}

func (sr *Git) Fetch(ctx context.Context, view *expression.InterpolationContext) (*runner.FunctionDescriptor, error) {
	url, err := expression.ExpandString(view, sr.url)
	if err != nil {
		return nil, fmt.Errorf("fetching git func: interpolating url: %w", err)
	}

	log.Debug(ctx, "fetching function from git repository", "url", url, "version", sr.version)

	dir, err := sr.fetcher.Get(ctx, url, sr.version)
	if err != nil {
		return nil, fmt.Errorf("fetching git func: %w", err)
	}

	specDef, err := NewFile(dir, sr.stepDir, sr.filename).Fetch(ctx, view)
	if err != nil {
		return nil, fmt.Errorf("fetching git func: %w", err)
	}

	return specDef, nil
}
