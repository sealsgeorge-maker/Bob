package stages

import (
	"context"
	"fmt"
	"path"
	"strconv"

	"gitlab.com/gitlab-org/gitlab-runner/functions/concrete/run/cacheprovider"
	"gitlab.com/gitlab-org/gitlab-runner/functions/concrete/run/env"
)

type CacheArchive struct {
	Key              string
	Untracked        bool
	Paths            []string
	ArchiverFormat   string
	CompressionLevel string
	Timeout          int
	Descriptor       cacheprovider.Descriptor
	OnSuccess        bool
	OnFailure        bool
}

func (s CacheArchive) Run(ctx context.Context, e *env.Env) error {
	if !s.shouldRun(e) {
		e.Debug("Skipping cache archiving for %s: not applicable for current job status", s.Key)
		return nil
	}

	archiverArgs := s.archiverArgs()
	if len(archiverArgs) == 0 {
		e.Debug("Skipping cache archiving for %s: no paths to archive", s.Key)
		return nil
	}

	e.Notice("Creating cache %s...", s.Key)

	archiveFile := path.Join(e.CacheDir, s.Key, "cache.zip")

	args := []string{
		"cache-archiver",
		"--file", archiveFile,
		"--timeout", strconv.Itoa(s.Timeout),
	}

	args = append(args, archiverArgs...)

	desc := s.Descriptor
	if desc.URL != "" {
		args = append(args, "--url", desc.URL)
	}

	for k, values := range desc.Headers {
		for _, v := range values {
			args = append(args, "--header", fmt.Sprintf("%s: %s", k, v))
		}
	}

	if err := e.RunnerCommand(ctx, desc.Env, args...); err != nil {
		e.Warning("Failed to create cache")
		return fmt.Errorf("archiving cache %s: %w", s.Key, err)
	}

	e.Notice("Created cache")
	return nil
}

func (s CacheArchive) shouldRun(e *env.Env) bool {
	if e.IsSuccessful() {
		return s.OnSuccess
	}
	return s.OnFailure
}

func (s CacheArchive) archiverArgs() []string {
	var args []string

	for _, p := range s.Paths {
		args = append(args, "--path", p)
	}

	if s.Untracked {
		args = append(args, "--untracked")
	}

	return args
}
