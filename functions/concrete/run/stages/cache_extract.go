package stages

import (
	"context"
	"fmt"
	"path"
	"strconv"

	"gitlab.com/gitlab-org/gitlab-runner/functions/concrete/run/cacheprovider"
	"gitlab.com/gitlab-org/gitlab-runner/functions/concrete/run/env"
)

type CacheSource struct {
	Key        string
	Descriptor cacheprovider.Descriptor
}

type CacheExtract struct {
	Sources              []CacheSource
	Timeout              int
	Concurrency          int
	MaxAttempts          int
	Paths                []string
	CleanupFailedExtract bool
}

func (s CacheExtract) Run(ctx context.Context, e *env.Env) error {
	if len(s.Sources) == 0 {
		e.Debug("Skipping cache extraction: no sources configured")
		return nil
	}

	for i, src := range s.Sources {
		if i == 0 {
			e.Notice("Checking cache for %s...", src.Key)
		} else {
			e.Notice("Checking cache for %s (fallback)...", src.Key)
		}

		attempts := s.MaxAttempts
		if attempts < 1 {
			attempts = 1
		}

		for attempt := 1; attempt <= attempts; attempt++ {
			if attempt > 1 {
				e.Warning("Retrying cache extraction (attempt %d/%d)...", attempt, attempts)
			}

			err := s.extract(ctx, e, src)
			if err == nil {
				e.Notice("Successfully extracted cache")
				continue
			}
			e.Warning("Failed to extract cache %s: %v", src.Key, err)

			if s.CleanupFailedExtract {
				// todo: Cleanup failed extraction... this functionality is likely broken in the abstract
				// shell. So if we want to keep this, we likely need a new implementation.
			}
		}
	}

	return nil
}

func (s CacheExtract) extract(ctx context.Context, e *env.Env, src CacheSource) error {
	archiveFile := path.Join(e.CacheDir, src.Key, "cache.zip")

	args := []string{
		"cache-extractor",
		"--file", archiveFile,
		"--timeout", strconv.Itoa(s.Timeout),
	}

	desc := src.Descriptor
	if desc.URL != "" {
		args = append(args, "--url", desc.URL)
	}

	for k, values := range desc.Headers {
		for _, v := range values {
			args = append(args, "--header", fmt.Sprintf("%s: %s", k, v))
		}
	}

	return e.RunnerCommand(ctx, desc.Env, args...)
}
