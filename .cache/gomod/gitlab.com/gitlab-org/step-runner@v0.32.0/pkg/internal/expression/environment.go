package expression

import "gitlab.com/gitlab-org/moa/stdlib"

// NewEnv creates a new moa environment.
//
// The environment contains the standard library function
// with an empty context. Use AddContext to add values
// to the context.
// This environment is shared between the step-runner
// and the runner (for job inputs interpolation).
func NewEnv() *stdlib.Env {
	env := stdlib.NewEnv()
	env.RegisterFunction(stdlib.Functions()...)
	return env
}
