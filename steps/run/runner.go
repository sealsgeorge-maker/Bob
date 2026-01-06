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
	WorkingDir         string
	CacheDir           string
	ArchiverStagingDir string
	Shell              string
	Timeout            time.Duration
	ID                 int64
	Token              string
	BaseURL            string
	Env                map[string]string

	GetSources       stages.GetSources
	CacheExtract     []stages.CacheExtract
	ArtifactExtract  []stages.ArtifactDownload
	Steps            []stages.Step
	CacheArchive     []stages.CacheArchive
	ArtifactsArchive []stages.ArtifactUpload
}

func New(options ...Option) (*Runner, error) {
	cfgFile, ok := os.LookupEnv("CI_CONCRETE_CONFIG")
	if !ok {
		return nil, fmt.Errorf("no concrete config found")
	}

	cfg, err := os.ReadFile(cfgFile)
	if err != nil {
		return nil, fmt.Errorf("reading concrete config: %w", err)
	}

	var config *Config
	if err := json.Unmarshal(cfg, &config); err != nil {
		return nil, err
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
		CacheDir:   config.CacheDir,
		StagingDir: config.ArchiverStagingDir,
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

func (r *Runner) section(ctx context.Context, name string, fn func(context.Context, *env.Env) error) error {
	const clear = "\033[0K"

	fmt.Fprintf(r.env.Stdout, "section_start:%d:%s\r\033[0K", time.Now().Unix(), name)
	defer func() {
		fmt.Fprintf(r.env.Stdout, "section_end:%d:%s\r\033[0K", time.Now().Unix(), name)
	}()

	return fn(ctx, r.env)
}

func (r *Runner) Run(ctx context.Context) error {
	if err := r.Prepare(context.Background()); err != nil {
		return err
	}

	if err := r.Steps(context.Background()); err != nil {
		return err
	}

	if err := r.Finalize(context.Background()); err != nil {
		return err
	}

	return nil
}

func (r *Runner) Prepare(ctx context.Context) error {
	if err := r.section(ctx, "get_sources", r.config.GetSources.Run); err != nil {
		return fmt.Errorf("fetching sources: %w", err)
	}

	for _, cache := range r.config.CacheExtract {
		if err := r.section(ctx, "restore_cache", cache.Run); err != nil {
			// only log err
			_ = err
		}
	}

	for _, artifact := range r.config.ArtifactExtract {
		if err := r.section(ctx, "download_artifacts", artifact.Run); err != nil {
			// only log err
			_ = err
		}
	}

	return nil
}

func (r *Runner) Steps(ctx context.Context) error {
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

func (r *Runner) Finalize(ctx context.Context) error {
	for _, cache := range r.config.CacheArchive {
		if err := r.section(ctx, "archive_cache", cache.Run); err != nil {
			// only log err
			_ = err
		}
	}

	for _, artifact := range r.config.ArtifactsArchive {
		if err := r.section(ctx, "upload_artifacts", artifact.Run); err != nil {
			return fmt.Errorf("archiving artifact: %w", err)
		}
	}

	return nil
}
