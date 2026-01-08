package run

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"gitlab.com/gitlab-org/gitlab-runner/steps/run/env"
	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/proto"
)

func ScriptSpec() *proto.Spec {
	return &proto.Spec{
		Spec: &proto.Spec_Content{
			Inputs:  map[string]*proto.Spec_Content_Input{},
			Outputs: map[string]*proto.Spec_Content_Output{},
		},
	}
}

func ScriptRun(ctx context.Context, stepsCtx *runner.StepsContext) error {
	cfgFile, ok := os.LookupEnv("CONFIG")
	if !ok {
		return fmt.Errorf("no environment variable CONFIG found")
	}

	cfg, err := os.ReadFile(cfgFile)
	if err != nil {
		return fmt.Errorf("reading config: %w", err)
	}

	var config *Config
	if err := json.Unmarshal(cfg, &config); err != nil {
		return fmt.Errorf("unmarshaling config: %w", err)
	}

	successful := true

	for idx, step := range config.Steps {
		run := (successful && step.OnSuccess) || (!successful && step.OnFailure)
		if !run {
			continue
		}

		err := section(ctx, fmt.Sprintf("step_script_%d", idx), step.Run)
		if err != nil {
			// todo: log error
			if step.AllowFailure {
				continue
			} else {
				successful = false
			}
		}
	}

	b.executeUserScript()

	r.env.Success = successful

	// todo: set error with exit code when successful = false

	return nil

}

func section(ctx context.Context, name string, fn func(context.Context, *env.Env) error) error {
	fmt.Fprintf(env.Stdout, "section_start:%d:%s\r\033[0K", time.Now().Unix(), name)
	defer func() {
		fmt.Fprintf(env.Stdout, "section_end:%d:%s\r\033[0K", time.Now().Unix(), name)
	}()

	return fn(ctx, env)
}
