package builder

import (
	"encoding/json"
	"errors"
	"path"
	"strconv"
	"strings"
	"time"

	"gitlab.com/fiveturns/cicdclient"
	"gitlab.com/fiveturns/cicdclient/spec"

	"gitlab.com/gitlab-org/gitlab-runner/steps/builder/variables"
	"gitlab.com/gitlab-org/gitlab-runner/steps/run"
	"gitlab.com/gitlab-org/gitlab-runner/steps/run/stages"
)

var (
	ErrCachePathTraversal = errors.New("cache path traversal")
)

func Build(meta cicdclient.Spec, options ...Option) ([]byte, error) {
	opts, err := newOptions(options)
	if err != nil {
		return nil, err
	}

	b := builder{
		opts: opts,
		meta: meta,
	}

	creds := meta.JobCredentials()

	config := run.Config{
		WorkingDir: opts.workingDir,
		Shell:      opts.shell,
		Timeout:    time.Duration(b.meta.RunnerInfo.Timeout) * time.Second,
		ID:         creds.GetID(),
		Token:      creds.GetToken(),
		BaseURL:    creds.GetBaseURL(),
		Env:        opts.variables.Env(),
	}

	var after []stages.Step
	for _, step := range b.meta.Steps {
		if step.Name == spec.StepNameAfterScript {
			after = append(after, stages.Step{
				Step:         string(step.Name),
				Script:       step.Script,
				AllowFailure: true,
				OnSuccess:    true,
				OnFailure:    true,
			})
		} else {
			config.Steps = append(config.Steps, stages.Step{
				Step:         string(step.Name),
				Script:       step.Script,
				AllowFailure: step.AllowFailure,
				OnSuccess:    step.When == "" || step.When == spec.WhenAlways || step.When == spec.WhenOnSuccess,
				OnFailure:    step.When == spec.WhenAlways || step.When == spec.WhenOnFailure,
			})
		}
	}
	config.Steps = append(config.Steps, after...)

	return json.Marshal(config)
}

type builder struct {
	opts buildOptions
	meta cicdclient.Spec
}
