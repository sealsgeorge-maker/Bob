package stages

import (
	"context"

	"gitlab.com/gitlab-org/gitlab-runner/steps/run/env"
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

func (s ArtifactUpload) Run(ctx context.Context, env *env.Env) error {
	switch {
	case s.OnFailure && !env.Success:
		env.Print("Uploading artifacts for failed job")
	case s.OnSuccess && env.Success:
		env.Print("Uploading artifacts for successful job")
	default:
		return nil
	}

	// todo: actual implementation, here we just dump the data
	env.Lol(s)

	return nil
}
