package stages

import (
	"context"

	"gitlab.com/gitlab-org/gitlab-runner/steps/run/env"
)

type Step struct {
	Step         string
	Script       []string
	AllowFailure bool
	OnSuccess    bool
	OnFailure    bool
}

func (s Step) Run(ctx context.Context, env *env.Env) error {
	env.Print("Executing " + s.Step)

	env.Lol(s)

	return nil
}
