package stages

import (
	"context"

	"gitlab.com/gitlab-org/gitlab-runner/steps/run/env"
)

type GetSources struct {
	AllowGitFetch     bool
	Checkout          bool
	MaxAttempts       int
	SubmoduleStrategy string
	LFSDisabled       bool
	Depth             int
	RepoURL           string
	Refspecs          []string
	SHA               string
	ObjectFormat      string
}

func (s GetSources) Run(ctx context.Context, env *env.Env) error {
	env.Print("Getting source from Git repository")

	// todo: actual implementation, here we just dump the data
	env.Lol(s)

	return nil
}
