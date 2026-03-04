package stages

import (
	"context"
	"fmt"
	"strconv"

	"gitlab.com/gitlab-org/gitlab-runner/functions/concrete/run/env"
)

type ArtifactDownload struct {
	ID               int64
	Token            string
	ArtifactName     string
	Filename         string
	DownloadAttempts int
	Concurrency      int // todo: use later
}

func (s ArtifactDownload) Run(ctx context.Context, e *env.Env) error {
	if s.Filename == "" {
		e.Debug("Skipping artifact download for %s (%d): no filename", s.ArtifactName, s.ID)
		return nil
	}

	args := []string{
		"artifacts-downloader",
		"--url", e.BaseURL,
		"--token", s.Token,
		"--id", strconv.FormatInt(s.ID, 10),
		// todo: Concurrency should eventually be passed, but at the moment it's picked up from
		// the environment variables.
	}

	attempts := s.DownloadAttempts
	if attempts < 1 {
		attempts = 1
	}

	var err error
	for i := 1; i <= attempts; i++ {
		if i > 1 {
			e.Warning("Retrying artifact download for %s (attempt %d/%d)...", s.ArtifactName, i, attempts)
		} else {
			e.Notice("Downloading artifacts for %s (%d)...", s.ArtifactName, s.ID)
		}

		err = e.RunnerCommand(ctx, nil, args...)
		if err == nil {
			return nil
		}
	}

	return fmt.Errorf("downloading artifacts for %s (%d): %w", s.ArtifactName, s.ID, err)
}
