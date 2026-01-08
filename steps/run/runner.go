package run

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"gitlab.com/fiveturns/cicdclient"

	"gitlab.com/gitlab-org/gitlab-runner/steps/run/env"
	"gitlab.com/gitlab-org/gitlab-runner/steps/run/stages"
)

type Runner struct {
	config *Config
	env    *env.Env
}

type Option func(*Runner) error

type Config struct {
	WorkingDir string
	Shell      string
	Timeout    time.Duration
	ID         int64
	Token      string
	BaseURL    string
	Env        map[string]string
	TLSCAFile  string

	Steps []stages.Step
}

func New(options ...Option) (*Runner, error) {
	cfgFile, ok := os.LookupEnv("CONFIG")
	if !ok {
		return nil, fmt.Errorf("no environment config found")
	}

	cfg, err := os.ReadFile(cfgFile)
	if err != nil {
		return nil, fmt.Errorf("reading config: %w", err)
	}

	var config *Config
	if err := json.Unmarshal(cfg, &config); err != nil {
		return nil, fmt.Errorf("unmarshaling config: %w", err)
	}

	// add program env vars only if they don't exist
	for _, variable := range os.Environ() {
		k, v, _ := strings.Cut(variable, "=")
		if _, ok := config.Env[k]; !ok {
			config.Env[k] = v
		}
	}

	env := &env.Env{
		Credentials: cicdclient.Credentials{
			ID:      config.ID,
			Token:   config.Token,
			BaseURL: config.BaseURL,
		},
		WorkingDir: config.WorkingDir,
		Shell:      config.Shell,
		Timeout:    config.Timeout,
		Env:        config.Env,
		Stdout:     os.Stdout,
		Stderr:     os.Stderr,
	}

	return &Runner{
		config: config,
		env:    env,
	}, nil
}

func (r *Runner) Run(ctx context.Context) error {
	successful := true

	for idx, step := range r.config.Steps {
		run := (successful && step.OnSuccess) || (!successful && step.OnFailure)
		if !run {
			continue
		}

		err := r.section(ctx, fmt.Sprintf("step_script_%d", idx), step.Run)
		if err != nil {
			// todo: log error
			if step.AllowFailure {
				continue
			} else {
				successful = false
			}
		}
	}

	r.env.Success = successful

	// todo: set error with exit code when successful = false

	return nil
}

func (r *Runner) section(ctx context.Context, name string, fn func(context.Context, *env.Env) error) error {
	fmt.Fprintf(r.env.Stdout, "section_start:%d:%s\r\033[0K", time.Now().Unix(), name)
	defer func() {
		fmt.Fprintf(r.env.Stdout, "section_end:%d:%s\r\033[0K", time.Now().Unix(), name)
	}()

	return fn(ctx, r.env)
}
