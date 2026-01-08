package common

import (
	"fmt"

	"gitlab.com/fiveturns/cicdclient"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/tls"
	"gitlab.com/gitlab-org/gitlab-runner/steps/builder"
)

func BuildStep(b *Build, meta cicdclient.Spec) (string, error) {
	var opts []builder.Option

	opts = append(opts,
		builder.WithShell(b.Runner.Shell),
		builder.WithWorkingDir(b.FullProjectDir()),
		builder.WithTLSCAFile(b.GetAllVariables().Get(tls.VariableCAFile)),
		builder.WithVariableProvider(b.GetAllVariables()),
	)

	config, err := builder.Build(meta, opts...)
	if err != nil {
		return "", err
	}

	// we should use inputs here, env values have limits
	template := `
spec:
---
run:
  - name: script_stage
    func: builtin://gitlab-runner/functions/script-stage
    env:
      CONFIG: %s`

	return fmt.Sprintf(template, config), nil
}
