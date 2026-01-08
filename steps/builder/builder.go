package builder

import (
	"encoding/json"
	"time"

	"gitlab.com/fiveturns/cicdclient"
	"gitlab.com/fiveturns/cicdclient/spec"

	"gitlab.com/gitlab-org/gitlab-runner/steps/run"
	"gitlab.com/gitlab-org/gitlab-runner/steps/run/stages"
)

func Build(meta cicdclient.Spec, options ...Option) ([]byte, error) {
	opts, err := newOptions(options)
	if err != nil {
		return nil, err
	}

	creds := meta.JobCredentials()

	config := run.Config{
		WorkingDir: opts.workingDir,
		Shell:      opts.shell,
		TLSCAFile:  opts.tlsCAFile,
		Timeout:    time.Duration(meta.RunnerInfo.Timeout) * time.Second,
		ID:         creds.GetID(),
		Token:      creds.GetToken(),
		BaseURL:    creds.GetBaseURL(),
		Env:        opts.variables.Env(),
	}

	var after []stages.Step
	for _, step := range meta.Steps {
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
