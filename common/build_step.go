package common

import (
	"gitlab.com/gitlab-org/gitlab-runner/cache"
	"gitlab.com/gitlab-org/gitlab-runner/steps/builder"
	"gitlab.com/gitlab-org/gitlab-runner/steps/cacheprovider"
)

func BuildStep(b *Build) {
	var opts []builder.Option

	opts = append(opts,
		builder.WithShell(b.Runner.Shell),
		builder.WithWorkingDir(b.FullProjectDir()),
		builder.WithVariableProvider(b.GetAllVariables()),
	)

	concrete, err := builder.Build(resp, opts...)
	if err != nil {
		return nil, err
	}

}
