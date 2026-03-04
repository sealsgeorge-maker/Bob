package stages

import (
	"context"
	"fmt"
	"strconv"

	"gitlab.com/gitlab-org/gitlab-runner/functions/concrete/run/env"
)

type ArtifactUpload struct {
	Untracked        bool
	Paths            []string
	Exclude          []string
	ArtifactName     string
	ExpireIn         string
	Format           string
	Type             string
	OnSuccess        bool
	OnFailure        bool
	CompressionLevel string
}

func (s ArtifactUpload) Run(ctx context.Context, e *env.Env) error {
	if !s.shouldRun(e) {
		e.Debug("Skipping artifact upload %q: not applicable for current job status", s.ArtifactName)
		return nil
	}

	archiverArgs := s.archiverArgs()
	if len(archiverArgs) == 0 {
		e.Debug("Skipping artifact upload %q: no paths to archive", s.ArtifactName)
		return nil
	}

	e.Notice("Uploading artifacts...")

	args := []string{
		"artifacts-uploader",
		"--url", e.BaseURL,
		"--token", e.Token,
		"--id", strconv.FormatInt(e.ID, 10),
	}

	args = append(args, archiverArgs...)

	if s.ArtifactName != "" {
		args = append(args, "--name", s.ArtifactName)
	}

	if s.ExpireIn != "" {
		args = append(args, "--expire-in", s.ExpireIn)
	}

	if s.Format != "" {
		args = append(args, "--artifact-format", s.Format)
	}

	if s.Type != "" {
		args = append(args, "--artifact-type", s.Type)
	}

	if s.CompressionLevel != "" {
		args = append(args, "--compression-level", s.CompressionLevel)
	}

	if err := e.RunnerCommand(ctx, nil, args...); err != nil {
		return fmt.Errorf("uploading artifacts %q: %w", s.ArtifactName, err)
	}

	return nil
}

func (s ArtifactUpload) shouldRun(e *env.Env) bool {
	if e.IsSuccessful() {
		return s.OnSuccess
	}
	return s.OnFailure
}

func (s ArtifactUpload) archiverArgs() []string {
	var args []string

	for _, p := range s.Paths {
		args = append(args, "--path", p)
	}

	for _, p := range s.Exclude {
		args = append(args, "--exclude", p)
	}

	if s.Untracked {
		args = append(args, "--untracked")
	}

	return args
}
