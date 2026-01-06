package stages

import (
	"context"

	"gitlab.com/gitlab-org/gitlab-runner/steps/run/env"
)

type ArtifactDownload struct {
	ID               int64
	Token            string
	ArtifactName     string
	Filename         string
	DownloadAttempts int
	Concurrency      int
}

func (s ArtifactDownload) Run(ctx context.Context, env *env.Env) error {
	env.Print("Downloading artifacts")

	// todo: actual implementation, here we just dump the data
	env.Lol(s)

	return nil
}
