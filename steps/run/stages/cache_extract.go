package stages

import (
	"context"

	"gitlab.com/gitlab-org/gitlab-runner/steps/cacheprovider"
	"gitlab.com/gitlab-org/gitlab-runner/steps/run/env"
)

type CacheExtract struct {
	Key         string
	Timeout     int
	Concurrency int
	Descriptor  cacheprovider.Descriptor
}

func (s CacheExtract) Run(ctx context.Context, env *env.Env) error {
	env.Print("Cache restore")

	// todo: actual implementation, here we just dump the data
	env.Lol(s)

	return nil
}
