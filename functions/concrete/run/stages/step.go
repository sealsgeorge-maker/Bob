package stages

import (
	"context"
	"fmt"
	"os"

	"gitlab.com/gitlab-org/gitlab-runner/functions/concrete/run/env"
	"gitlab.com/gitlab-org/gitlab-runner/functions/concrete/run/stages/internal/scriptwriter"
)

type Step struct {
	Step         string
	Script       []string
	AllowFailure bool
	OnSuccess    bool
	OnFailure    bool

	Debug             bool
	BashExitCodeCheck bool
}

func (s Step) Run(ctx context.Context, e *env.Env) error {
	if len(s.Script) == 0 {
		return nil
	}

	if !s.shouldRun(e) {
		e.Debug("Skipping step %s: not applicable for current job status", s.Step)
		return nil
	}

	script := scriptwriter.Build(e.Shell, s.Script, s.BashExitCodeCheck, s.Debug)
	if err := shell(ctx, e, script); err != nil {
		if s.AllowFailure {
			e.Warning("Step %s failed (allow_failure): %v", s.Step, err)
			return nil
		}
		return fmt.Errorf("step %s: %w", s.Step, err)
	}

	return nil
}

func (s Step) shouldRun(e *env.Env) bool {
	if e.IsSuccessful() {
		return s.OnSuccess
	}
	return s.OnFailure
}

func shell(ctx context.Context, e *env.Env, script string) error {
	ext := ".sh"
	if e.Shell == "pwsh" || e.Shell == "powershell" {
		ext = ".ps1"
	}

	f, err := os.CreateTemp("", "runner-script-*"+ext)
	if err != nil {
		return fmt.Errorf("creating script file: %w", err)
	}
	defer os.Remove(f.Name())

	if _, err := f.WriteString(script); err != nil {
		f.Close()
		return fmt.Errorf("writing script file: %w", err)
	}
	f.Close()

	if err := os.Chmod(f.Name(), 0o700); err != nil {
		return fmt.Errorf("setting script permissions: %w", err)
	}

	return e.Command(ctx, f.Name(), nil)
}
