package run

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gitlab.com/gitlab-org/gitlab-runner/functions/concrete/run/env"
	"gitlab.com/gitlab-org/gitlab-runner/functions/concrete/run/stages"
	"gitlab.com/gitlab-org/step-runner/pkg/runner"
)

const afterScriptStepName = "after_script"

var (
	ErrJobScriptTimeout = errors.New("job script timeout exceeded")
	ErrJobCanceled      = errors.New("job canceled")
)

type ExitError struct {
	Inner    error
	ExitCode int
}

func (e *ExitError) Error() string { return e.Inner.Error() }
func (e *ExitError) Unwrap() error { return e.Inner }

type Runner struct {
	config *Config
	env    *env.Env
}

type Option func(*Runner) error

type Config struct {
	CacheDir                string        `json:"cache_dir"`
	ArchiverStagingDir      string        `json:"archiver_staging_dir"`
	Shell                   string        `json:"shell"`
	Timeout                 time.Duration `json:"timeout"`
	ScriptTimeout           time.Duration `json:"script_timeout,omitempty"`
	AfterScriptTimeout      time.Duration `json:"after_script_timeout,omitempty"`
	AfterScriptIgnoreErrors bool          `json:"after_script_ignore_errors"`
	ID                      int64         `json:"id"`
	Token                   string        `json:"token"`
	BaseURL                 string        `json:"base_url"`

	GetSources       stages.GetSources         `json:"get_sources"`
	CacheExtract     []stages.CacheExtract     `json:"cache_extract,omitempty"`
	ArtifactExtract  []stages.ArtifactDownload `json:"artifact_extract,omitempty"`
	Steps            []stages.Step             `json:"steps"`
	CacheArchive     []stages.CacheArchive     `json:"cache_archive,omitempty"`
	ArtifactsArchive []stages.ArtifactUpload   `json:"artifacts_archive,omitempty"`
}

func New(config Config, stepsCtx *runner.StepsContext, options ...Option) (*Runner, error) {
	e := &env.Env{
		ID:         config.ID,
		Token:      config.Token,
		BaseURL:    config.BaseURL,
		WorkingDir: stepsCtx.WorkDir(),
		CacheDir:   config.CacheDir,
		StagingDir: config.ArchiverStagingDir,
		Shell:      config.Shell,
		Timeout:    config.Timeout,
		GitLabEnv:  make(map[string]string),
		Success:    true,
	}
	e.Stdout, e.Stderr = stepsCtx.Pipe()

	env := stepsCtx.GetEnvs()
	for key, value := range stepsCtx.View().Vars {
		env[key] = value.GetStringValue()
	}
	e.Env = env

	r := &Runner{config: &config, env: e}

	for _, opt := range options {
		if err := opt(r); err != nil {
			return nil, err
		}
	}

	return r, nil
}

// Run executes the full job lifecycle.
func (r *Runner) Run(ctx context.Context) error {
	jobCtx, jobCancel := r.withTimeout(ctx, r.config.Timeout)
	defer jobCancel()
	defer r.cleanup()

	if err := r.setupGitlabEnv(); err != nil {
		return fmt.Errorf("setting up GITLAB_ENV: %w", err)
	}

	if err := r.prepare(jobCtx); err != nil {
		return err
	}

	scriptErr := r.executeSteps(jobCtx)
	cacheErr, artifactErr := r.finalize(jobCtx)

	return pickPriorityError(scriptErr, cacheErr, artifactErr)
}

func (r *Runner) prepare(ctx context.Context) error {
	if err := r.section(ctx, "get_sources", r.config.GetSources.Run); err != nil {
		return fmt.Errorf("fetching sources: %w", err)
	}

	for i, cache := range r.config.CacheExtract {
		if len(cache.Sources) == 0 {
			continue
		}
		if err := r.section(ctx, fmt.Sprintf("restore_cache_%d", i), cache.Run); err != nil {
			r.logWarning("Failed to restore cache %q: %v", cache.Sources[0].Key, err)
		}
	}

	for i, artifact := range r.config.ArtifactExtract {
		if err := r.section(ctx, fmt.Sprintf("download_artifacts_%d", i), artifact.Run); err != nil {
			r.logWarning("Failed to download artifact %q: %v", artifact.ArtifactName, err)
		}
	}

	return nil
}

// executeSteps runs all steps, switching from the script timeout to the
// after-script timeout at the after_script boundary.
func (r *Runner) executeSteps(jobCtx context.Context) error {
	scriptSteps, afterSteps := r.config.Steps, []stages.Step(nil)
	for i, step := range r.config.Steps {
		if step.Step == afterScriptStepName {
			scriptSteps, afterSteps = r.config.Steps[:i], r.config.Steps[i:]
			break
		}
	}

	scriptErr := r.runScriptSteps(jobCtx, scriptSteps)

	r.env.Success = (scriptErr == nil)

	r.runAfterScriptSteps(jobCtx, afterSteps, &scriptErr)

	return scriptErr
}

func (r *Runner) runScriptSteps(jobCtx context.Context, steps []stages.Step) error {
	scriptCtx, cancel := r.withTimeout(jobCtx, r.config.ScriptTimeout)
	defer cancel()

	var scriptErr error
	for i, step := range steps {
		r.loadGitlabEnv()

		if err := r.section(scriptCtx, fmt.Sprintf("step_%d_%s", i, step.Step), step.Run); err != nil {
			scriptErr = err
			r.env.Success = false
		}
	}

	return r.classifyScriptContextError(jobCtx, scriptCtx, scriptErr)
}

// runAfterScriptSteps executes after_script steps under their own timeout.
// It may promote an after-script error into *scriptErr when appropriate.
func (r *Runner) runAfterScriptSteps(jobCtx context.Context, steps []stages.Step, scriptErr *error) {
	afterCtx, cancel := r.withTimeout(jobCtx, r.config.AfterScriptTimeout)
	defer cancel()

	for i, step := range steps {
		r.loadGitlabEnv()

		afterErr := r.section(afterCtx, fmt.Sprintf("after_script_%d", i), step.Run)
		if afterErr == nil {
			continue
		}

		if errors.Is(jobCtx.Err(), context.DeadlineExceeded) {
			break
		}

		if r.config.AfterScriptIgnoreErrors {
			r.logWarning("after_script failed, but job will continue unaffected: %v", afterErr)
		} else if *scriptErr == nil {
			*scriptErr = afterErr
		}
	}
}

func (r *Runner) finalize(ctx context.Context) (cacheErr, artifactErr error) {
	r.loadGitlabEnv()

	for i, cache := range r.config.CacheArchive {
		if err := r.section(ctx, fmt.Sprintf("archive_cache_%d", i), cache.Run); err != nil {
			r.logWarning("Failed to archive cache %q: %v", cache.Key, err)
			if cacheErr == nil {
				cacheErr = err
			}
		}
	}

	for i, artifact := range r.config.ArtifactsArchive {
		if err := r.section(ctx, fmt.Sprintf("upload_artifacts_%d", i), artifact.Run); err != nil {
			r.logWarning("Failed to upload artifact %q: %v", artifact.ArtifactName, err)
			if artifactErr == nil {
				artifactErr = err
			}
		}
	}

	return cacheErr, artifactErr
}

// classifyScriptContextError checks whether a cancellation or script-level
// timeout occurred, and wraps the error accordingly.
func (r *Runner) classifyScriptContextError(jobCtx, scriptCtx context.Context, err error) error {
	switch {
	case jobCtx.Err() == nil && errors.Is(scriptCtx.Err(), context.Canceled):
		r.logWarning("Script canceled externally (UI, API)")
		return &ExitError{Inner: ErrJobCanceled, ExitCode: 1}

	case !errors.Is(jobCtx.Err(), context.DeadlineExceeded) &&
		errors.Is(scriptCtx.Err(), context.DeadlineExceeded):
		return &ExitError{
			Inner:    fmt.Errorf("%w: %w", ErrJobScriptTimeout, scriptCtx.Err()),
			ExitCode: 1,
		}
	}

	return err
}

func pickPriorityError(scriptErr, cacheErr, artifactErr error) error {
	switch {
	case scriptErr != nil:
		return scriptErr
	case cacheErr != nil:
		return cacheErr
	default:
		return artifactErr
	}
}

// withTimeout returns the parent context unchanged when d is zero.
func (r *Runner) withTimeout(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if d > 0 {
		return context.WithTimeout(parent, d)
	}
	return parent, func() {}
}

func (r *Runner) section(ctx context.Context, name string, fn func(context.Context, *env.Env) error) error {
	fmt.Fprintf(r.env.Stdout, "section_start:%d:%s\r\033[0K", time.Now().Unix(), name)
	defer fmt.Fprintf(r.env.Stdout, "section_end:%d:%s\r\033[0K", time.Now().Unix(), name)

	return fn(ctx, r.env)
}

func (r *Runner) logWarning(format string, args ...interface{}) {
	msg := fmt.Sprintf(format, args...)
	fmt.Fprintf(r.env.Stderr, "\033[33mWARNING: %s\033[0m\n", msg)
}

// setupGitlabEnv creates the GITLAB_ENV file so user scripts can append
// KEY=VALUE lines to define dynamic variables for subsequent steps.
func (r *Runner) setupGitlabEnv() error {
	tmpDir := r.env.WorkingDir + ".tmp"
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return err
	}

	envFile := filepath.Join(tmpDir, "gitlab_runner_env")
	if err := os.WriteFile(envFile, nil, 0o600); err != nil {
		return err
	}

	r.env.GitLabEnvFile = envFile
	r.env.GitLabEnv["GITLAB_ENV"] = envFile

	return nil
}

// loadGitlabEnv rebuilds the dynamic variable overlay from the GITLAB_ENV
// file. The file is the sole source of truth, so the overlay is recreated
// from scratch each time.
func (r *Runner) loadGitlabEnv() {
	if r.env.GitLabEnvFile == "" {
		return
	}

	overlay := map[string]string{
		"GITLAB_ENV": r.env.GitLabEnvFile,
	}

	data, err := os.ReadFile(r.env.GitLabEnvFile)
	if err != nil {
		return
	}

	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			overlay[k] = v
		}
	}

	r.env.GitLabEnv = overlay
}

func (r *Runner) cleanup() {
	if r.env.GitLabEnvFile != "" {
		os.Remove(r.env.GitLabEnvFile)
	}
}
