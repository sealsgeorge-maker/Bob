//go:build !integration

package run

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/functions/concrete/run/env"
	"gitlab.com/gitlab-org/gitlab-runner/functions/concrete/run/stages"
)

func testRunner(t *testing.T, cfg *Config) *Runner {
	t.Helper()

	if cfg == nil {
		cfg = &Config{}
	}

	tmpDir := t.TempDir()
	workDir := filepath.Join(tmpDir, "work")
	require.NoError(t, os.MkdirAll(workDir, 0o755))

	e := &env.Env{
		WorkingDir: workDir,
		Shell:      "bash",
		Env:        map[string]string{},
		GitLabEnv:  map[string]string{},
		Stdout:     &bytes.Buffer{},
		Stderr:     &bytes.Buffer{},
	}

	return &Runner{config: cfg, env: e}
}

func runnerStdout(r *Runner) string {
	return r.env.Stdout.(*bytes.Buffer).String()
}

func runnerStderr(r *Runner) string {
	return r.env.Stderr.(*bytes.Buffer).String()
}

func TestPickPriorityError(t *testing.T) {
	errScript := errors.New("script")
	errCache := errors.New("cache")
	errArtifact := errors.New("artifact")

	tests := []struct {
		name       string
		script     error
		cache      error
		artifact   error
		wantErr    error
		wantNilErr bool
	}{
		{
			name:     "script wins over all",
			script:   errScript,
			cache:    errCache,
			artifact: errArtifact,
			wantErr:  errScript,
		},
		{
			name:     "cache wins when no script error",
			cache:    errCache,
			artifact: errArtifact,
			wantErr:  errCache,
		},
		{
			name:     "artifact wins when no script or cache error",
			artifact: errArtifact,
			wantErr:  errArtifact,
		},
		{
			name:       "all nil returns nil",
			wantNilErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := pickPriorityError(tt.script, tt.cache, tt.artifact)
			if tt.wantNilErr {
				assert.NoError(t, got)
			} else {
				assert.Equal(t, tt.wantErr, got)
			}
		})
	}
}

func TestClassifyScriptContextError(t *testing.T) {
	tests := []struct {
		name      string
		jobCtx    func() (context.Context, context.CancelFunc)
		scriptCtx func() (context.Context, context.CancelFunc)
		inputErr  error
		wantInner error
		wantNil   bool
		wantPass  bool // expect inputErr returned as-is
	}{
		{
			name:   "external cancel: job alive, script canceled",
			jobCtx: func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
			scriptCtx: func() (context.Context, context.CancelFunc) {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return ctx, cancel
			},
			wantInner: ErrJobCanceled,
		},
		{
			name:   "script deadline: job alive, script deadline exceeded",
			jobCtx: func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
			scriptCtx: func() (context.Context, context.CancelFunc) {
				return context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
			},
			wantInner: ErrJobScriptTimeout,
		},
		{
			name:   "passthrough: both contexts alive",
			jobCtx: func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
			scriptCtx: func() (context.Context, context.CancelFunc) {
				return context.WithCancel(context.Background())
			},
			inputErr: errors.New("original"),
			wantPass: true,
		},
		{
			name:   "nil everything",
			jobCtx: func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
			scriptCtx: func() (context.Context, context.CancelFunc) {
				return context.WithCancel(context.Background())
			},
			wantNil: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := testRunner(t, nil)

			jobCtx, jobCancel := tt.jobCtx()
			defer jobCancel()
			scriptCtx, scriptCancel := tt.scriptCtx()
			defer scriptCancel()

			got := r.classifyScriptContextError(jobCtx, scriptCtx, tt.inputErr)

			switch {
			case tt.wantNil:
				assert.NoError(t, got)
			case tt.wantPass:
				assert.Equal(t, tt.inputErr, got)
			default:
				var exitErr *ExitError
				require.True(t, errors.As(got, &exitErr))
				assert.ErrorIs(t, exitErr.Inner, tt.wantInner)
			}
		})
	}
}

func TestWithTimeout(t *testing.T) {
	tests := []struct {
		name        string
		duration    time.Duration
		hasDeadline bool
	}{
		{
			name:        "zero duration gives cancellable context without deadline",
			duration:    0,
			hasDeadline: false,
		},
		{
			name:        "positive duration gives context with deadline",
			duration:    time.Hour,
			hasDeadline: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := testRunner(t, nil)

			ctx, cancel := r.withTimeout(context.Background(), tt.duration)
			defer cancel()

			_, has := ctx.Deadline()
			assert.Equal(t, tt.hasDeadline, has)

			// Both cases should be cancellable.
			cancel()
			assert.Error(t, ctx.Err())
		})
	}
}

func TestGitlabEnv_Setup(t *testing.T) {
	r := testRunner(t, &Config{})
	require.NoError(t, r.setupGitlabEnv())

	assert.NotEmpty(t, r.env.GitLabEnvFile)
	assert.FileExists(t, r.env.GitLabEnvFile)
	assert.Equal(t, r.env.GitLabEnvFile, r.env.GitLabEnv["GITLAB_ENV"])
}

func TestGitlabEnv_Load(t *testing.T) {
	tests := []struct {
		name     string
		content  string
		wantVars map[string]string
		wantGone []string
	}{
		{
			name:    "single variable",
			content: "MY_VAR=hello\n",
			wantVars: map[string]string{
				"MY_VAR": "hello",
			},
		},
		{
			name:    "overwrite on reload",
			content: "FOO=baz\n",
			wantVars: map[string]string{
				"FOO": "baz",
			},
		},
		{
			name:     "cleared when removed from file",
			content:  "",
			wantGone: []string{"FOO", "MY_VAR"},
		},
		{
			name:    "multiple variables",
			content: "A=1\nB=2\nC=3\n",
			wantVars: map[string]string{
				"A": "1",
				"B": "2",
				"C": "3",
			},
		},
		{
			name:    "value containing equals sign",
			content: "DSN=host=localhost port=5432\n",
			wantVars: map[string]string{
				"DSN": "host=localhost port=5432",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := testRunner(t, &Config{})
			require.NoError(t, r.setupGitlabEnv())

			require.NoError(t, os.WriteFile(r.env.GitLabEnvFile, []byte(tt.content), 0o600))
			r.loadGitlabEnv()

			for k, v := range tt.wantVars {
				assert.Equal(t, v, r.env.GitLabEnv[k], "expected %s=%s", k, v)
			}
			for _, k := range tt.wantGone {
				_, exists := r.env.GitLabEnv[k]
				assert.False(t, exists, "%s should not exist", k)
			}

			// GITLAB_ENV path should always be preserved.
			assert.Equal(t, r.env.GitLabEnvFile, r.env.GitLabEnv["GITLAB_ENV"])
		})
	}
}

func TestGitlabEnv_LoadMissingFile(t *testing.T) {
	r := testRunner(t, &Config{})
	require.NoError(t, r.setupGitlabEnv())

	os.Remove(r.env.GitLabEnvFile)
	r.loadGitlabEnv()

	assert.Contains(t, runnerStderr(r), "Failed to read GITLAB_ENV file")
}

func TestGitlabEnv_LoadNoopWithoutSetup(t *testing.T) {
	r := testRunner(t, &Config{})

	// loadGitlabEnv with no file set should be a no-op, not panic.
	assert.NotPanics(t, func() { r.loadGitlabEnv() })
}

func TestGitlabEnv_Cleanup(t *testing.T) {
	r := testRunner(t, &Config{})
	require.NoError(t, r.setupGitlabEnv())

	envFile := r.env.GitLabEnvFile
	assert.FileExists(t, envFile)

	r.cleanup()
	assert.NoFileExists(t, envFile)
}

func TestAfterScript_ErrorHandling(t *testing.T) {
	tests := []struct {
		name            string
		ignoreErrors    bool
		existingErr     error
		wantErrNil      bool
		wantOriginalErr bool
		wantStderr      string
	}{
		{
			name:         "ignore errors: after_script failure is logged and suppressed",
			ignoreErrors: true,
			wantErrNil:   true,
			wantStderr:   "after_script failed, but job will continue unaffected",
		},
		{
			name:       "do not ignore: after_script error promoted when no script error",
			wantErrNil: false,
		},
		{
			name:            "do not ignore: original script error preserved",
			existingErr:     errors.New("original script error"),
			wantOriginalErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := testRunner(t, &Config{
				AfterScriptIgnoreErrors: tt.ignoreErrors,
				Steps: []stages.Step{
					{Step: afterScriptStepName, Script: []string{"exit 1"}, OnSuccess: true, OnFailure: true},
				},
			})

			scriptErr := tt.existingErr
			r.runAfterScriptSteps(context.Background(), r.config.Steps, &scriptErr)

			switch {
			case tt.wantErrNil:
				assert.NoError(t, scriptErr)
			case tt.wantOriginalErr:
				assert.Equal(t, tt.existingErr, scriptErr)
			default:
				assert.Error(t, scriptErr)
			}

			if tt.wantStderr != "" {
				assert.Contains(t, runnerStderr(r), tt.wantStderr)
			}
		})
	}
}

func TestAfterScript_SetsScriptCancelNil(t *testing.T) {
	tests := []struct {
		name  string
		steps []stages.Step
	}{
		{
			name:  "with steps",
			steps: []stages.Step{{Step: afterScriptStepName, Script: []string{}, OnSuccess: true, OnFailure: true}},
		},
		{
			name:  "empty steps",
			steps: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := testRunner(t, &Config{})

			var scriptErr error
			r.runAfterScriptSteps(context.Background(), tt.steps, &scriptErr)

			r.mu.Lock()
			assert.Nil(t, r.scriptCancel)
			r.mu.Unlock()
		})
	}
}

func TestCancel_NilScriptCancel_DoesNotPanic(t *testing.T) {
	r := testRunner(t, &Config{})

	r.mu.Lock()
	r.scriptCancel = nil
	r.mu.Unlock()

	assert.NotPanics(t, func() { r.Cancel() })
}

func TestSection_OutputFormat(t *testing.T) {
	r := testRunner(t, nil)

	err := r.section(context.Background(), "test_section", func(_ context.Context, _ *env.Env) error {
		return nil
	})
	require.NoError(t, err)

	out := runnerStdout(r)
	assert.Contains(t, out, "section_start:")
	assert.Contains(t, out, "test_section")
	assert.Contains(t, out, "section_end:")
}

func TestSection_PropagatesError(t *testing.T) {
	r := testRunner(t, nil)
	want := errors.New("section failed")

	got := r.section(context.Background(), "failing", func(_ context.Context, _ *env.Env) error {
		return want
	})
	assert.Equal(t, want, got)
}

func TestExecuteSteps_SuccessFlow(t *testing.T) {
	r := testRunner(t, &Config{
		Steps: []stages.Step{
			{Step: "build", Script: []string{}, OnSuccess: true},
			{Step: afterScriptStepName, Script: []string{}, OnSuccess: true, OnFailure: true},
		},
	})

	err := r.executeSteps(context.Background())
	assert.NoError(t, err)
	assert.True(t, r.env.IsSuccessful())
}

func TestExecuteSteps_ScriptFailureSetsSuccessFalse(t *testing.T) {
	r := testRunner(t, &Config{
		Steps: []stages.Step{
			{Step: "build", Script: []string{"exit 1"}, OnSuccess: true},
			{Step: afterScriptStepName, Script: []string{}, OnSuccess: true, OnFailure: true},
		},
	})

	err := r.executeSteps(context.Background())
	assert.Error(t, err)
	assert.False(t, r.env.IsSuccessful())
}

func TestExecuteSteps_AfterScriptRunsOnFailure(t *testing.T) {
	r := testRunner(t, &Config{
		Steps: []stages.Step{
			{Step: "build", Script: []string{"exit 1"}, OnSuccess: true},
			{Step: afterScriptStepName, Script: []string{"echo after"}, OnSuccess: true, OnFailure: true},
		},
	})

	_ = r.executeSteps(context.Background())
	assert.Contains(t, runnerStdout(r), "after_script")
}

func TestScriptTimeout(t *testing.T) {
	r := testRunner(t, &Config{
		ScriptTimeout: 100 * time.Millisecond,
		Steps: []stages.Step{
			{Step: "script", Script: []string{"sleep 10"}, OnSuccess: true},
		},
	})

	err := r.executeSteps(context.Background())
	require.Error(t, err)

	var exitErr *ExitError
	if errors.As(err, &exitErr) {
		assert.ErrorIs(t, exitErr.Inner, ErrJobScriptTimeout)
	}
}

func TestAfterScriptTimeout_IndependentOfScriptTimeout(t *testing.T) {
	r := testRunner(t, &Config{
		ScriptTimeout:      50 * time.Millisecond,
		AfterScriptTimeout: 500 * time.Millisecond,
		Steps: []stages.Step{
			{Step: "script", Script: []string{"sleep 10"}, OnSuccess: true},
			{Step: afterScriptStepName, Script: []string{"echo after_ran"}, OnSuccess: true, OnFailure: true},
		},
	})

	err := r.executeSteps(context.Background())
	require.Error(t, err)

	// After-script should have run under its own timeout.
	assert.Contains(t, runnerStdout(r), "after_script")
}

func TestJobTimeout(t *testing.T) {
	r := testRunner(t, &Config{
		Timeout: 100 * time.Millisecond,
		GetSources: stages.GetSources{
			GitStrategy: "none",
			MaxAttempts: 1,
		},
		Steps: []stages.Step{
			{Step: "script", Script: []string{"sleep 10"}, OnSuccess: true},
		},
	})

	err := r.Run(context.Background())
	assert.Error(t, err)
}

func TestCancel_DuringScripts(t *testing.T) {
	r := testRunner(t, &Config{
		GetSources: stages.GetSources{GitStrategy: "none", MaxAttempts: 1},
		Steps: []stages.Step{
			{Step: "script", Script: []string{"sleep 60"}, OnSuccess: true},
			{Step: afterScriptStepName, Script: []string{"echo after"}, OnSuccess: true, OnFailure: true},
		},
	})

	done := make(chan error, 1)
	go func() { done <- r.Run(context.Background()) }()

	time.Sleep(100 * time.Millisecond)
	r.Cancel()

	err := <-done
	require.Error(t, err)

	var exitErr *ExitError
	if errors.As(err, &exitErr) {
		assert.ErrorIs(t, exitErr.Inner, ErrJobCanceled)
	}
}

func TestCIJobStatus(t *testing.T) {
	tests := []struct {
		name    string
		success bool
		want    string
	}{
		{"set on success", true, "success"},
		{"set on failure", false, "failed"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := testRunner(t, &Config{})
			r.env.SetSuccess(tt.success)
			assert.Equal(t, tt.want, r.env.Env["CI_JOB_STATUS"])
		})
	}
}

func TestPrepare_NonFatalFailures(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
	}{
		{
			name: "cache restore failure",
			cfg: Config{
				GetSources: stages.GetSources{GitStrategy: "none", MaxAttempts: 1},
				CacheExtract: []stages.CacheExtract{
					{Sources: []stages.CacheSource{{Key: "bad"}}},
				},
			},
		},
		{
			name: "artifact download failure",
			cfg: Config{
				GetSources: stages.GetSources{GitStrategy: "none", MaxAttempts: 1},
				ArtifactExtract: []stages.ArtifactDownload{
					{ArtifactName: "bad", Filename: "bad.zip", DownloadAttempts: 1},
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := testRunner(t, &tt.cfg)
			err := r.prepare(context.Background())
			assert.NoError(t, err)
		})
	}
}

func TestRun_StrategyNone(t *testing.T) {
	tests := []struct {
		name    string
		script  []string
		wantErr bool
	}{
		{
			name:   "empty script succeeds",
			script: []string{},
		},
		{
			name:    "failing script surfaces error",
			script:  []string{"exit 1"},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := testRunner(t, &Config{
				GetSources: stages.GetSources{GitStrategy: "none", MaxAttempts: 1},
				Steps: []stages.Step{
					{Step: "script", Script: tt.script, OnSuccess: true},
				},
			})

			err := r.Run(context.Background())
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}
