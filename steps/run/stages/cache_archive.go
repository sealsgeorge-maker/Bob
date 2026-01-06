package stages

import (
	"context"

	"gitlab.com/gitlab-org/gitlab-runner/steps/cacheprovider"
	"gitlab.com/gitlab-org/gitlab-runner/steps/run/env"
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

func (s CacheArchive) Run(ctx context.Context, env *env.Env) error {
	switch {
	case s.OnFailure && !env.Success:
		env.Print("Saving cache for failed job")
	case s.OnSuccess && env.Success:
		env.Print("Saving cache for successful job")
	default:
		return nil
	}

	// todo: actual implementation, here we just dump the data
	env.Lol(s)

	return nil
}
