package function

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/internal/expression"
	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/gracefulexitcmd"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"
	"gitlab.com/gitlab-org/step-runner/proto"
)

// Exec is a function that executes a command.
type Exec struct {
	loadedFrom runner.StepReference
	params     *runner.StepParams
	funcDesc   *runner.FunctionDescriptor
}

func NewExec(loadedFrom runner.StepReference, params *runner.StepParams, funcDesc *runner.FunctionDescriptor) *Exec {
	return &Exec{
		loadedFrom: loadedFrom,
		params:     params,
		funcDesc:   funcDesc,
	}
}

func (s *Exec) Describe() string {
	return fmt.Sprintf("executable step %q", strings.Join(s.funcDesc.ExecCommand(), " "))
}

func (s *Exec) Run(ctx context.Context, stepsCtx *runner.StepsContext) (*proto.StepResult, error) {
	log.Notice(ctx, "Running step", "name", s.loadedFrom.Describe())

	result := runner.NewStepResultBuilder(s.loadedFrom, s.params, s.funcDesc)

	if err := result.ObserveEnv(stepsCtx.ExpandAndApplyEnv(s.funcDesc.Env())); err != nil {
		return result.BuildFailure(), fmt.Errorf("expand step env: %w", err)
	}

	if err := result.ObserveExecutedCmd(s.execCommand(ctx, stepsCtx)); err != nil {
		return result.BuildFailure(), fmt.Errorf("exec: %w", err)
	}

	if err := result.ObserveOutputs(s.readOutputs(ctx, stepsCtx)); err != nil {
		return result.BuildFailure(), fmt.Errorf("output file: %w", err)
	}

	exports, err := result.ObserveExports(stepsCtx.ReadExportedEnv(ctx))
	if err != nil {
		return result.BuildFailure(), fmt.Errorf("export file: %w", err)
	}

	stepsCtx.AddGlobalEnv(exports)
	return result.Build(), nil
}

func (s *Exec) execCommand(ctx context.Context, stepsCtx *runner.StepsContext) (*runner.ExecResult, error) {
	cmdArgs := []string{}

	for i, arg := range s.funcDesc.ExecCommand() {
		res, err := expression.ExpandString(stepsCtx.View(), arg)
		if err != nil {
			return nil, fmt.Errorf("interpolate command argument %q: %w", arg, err)
		}

		// Special case: automatically convert Unix-style paths to OS-specific paths
		// for the first argument only (the executable path). This allows step YAML
		// files to use Unix path conventions even on Windows.
		//
		// Note: Other arguments are NOT converted automatically. If a non-executable
		// argument needs OS-specific path separators, the step YAML must use expression
		// values like ${{ func_dir }} which are already OS-native, or a future to_path()
		// function when available.
		if runtime.GOOS == "windows" && i == 0 && strings.Contains(res, "/") {
			// Preserve relative path prefix when converting
			if strings.HasPrefix(res, "./") {
				res = ".\\" + filepath.Clean(filepath.FromSlash(res[2:]))
			} else {
				res = filepath.Clean(filepath.FromSlash(res))
			}
		}

		cmdArgs = append(cmdArgs, res)
	}

	workDir, err := s.determineWorkDir(stepsCtx)
	if err != nil {
		return nil, err
	}

	jobCtrl := stepsCtx.JobCtrl()
	cancelCtx, cancel := jobCtrl.ListenCancel(ctx)
	defer cancel()

	cmd := gracefulexitcmd.New(cancelCtx, jobCtrl.GracefulExitDelay, cmdArgs[0], cmdArgs[1:]...)
	cmd.Dir = workDir
	cmd.Env = stepsCtx.GetEnvList()
	cmd.Stdout, cmd.Stderr = stepsCtx.Pipe()

	err = cmd.Run()

	// Job cancellation or context timeout can manifest as exec.Cmd.Run() returning a context.Cancelled,
	// context.DeadlineExceeded, or some other error. In the latter case we need to look at the context
	// itself to see if it was cancelled.
	if err != nil && cancelCtx.Err() != nil {
		err = errors.Join(err, cancelCtx.Err())
	}
	execResult := runner.NewExecResult(cmd.Dir, cmd.Args, s.getExitCode(cmd.Cmd))

	if err != nil {
		return execResult, err
	}

	return execResult, nil
}

func (s *Exec) determineWorkDir(stepsCtx *runner.StepsContext) (string, error) {
	workDir := s.funcDesc.ExecWorkDir()

	if workDir == "" {
		return stepsCtx.WorkDir(), nil
	}

	res, err := expression.ExpandString(stepsCtx.View(), workDir)
	if err != nil {
		return "", fmt.Errorf("interpolate workdir %q: %w", workDir, err)
	}

	return res, nil
}

// getExitCode safely extracts the exit code from a command, handling the case
// where ProcessState is nil (command failed to start).
func (s *Exec) getExitCode(cmd *exec.Cmd) int {
	if cmd.ProcessState != nil {
		return cmd.ProcessState.ExitCode()
	}

	return -1
}

func (s *Exec) readOutputs(ctx context.Context, stepsCtx *runner.StepsContext) (map[string]*structpb.Value, error) {
	if s.funcDesc.IsDelegateOutputs() {
		stepResult, err := stepsCtx.ReadOutputStepResult(ctx)
		if err != nil {
			return nil, fmt.Errorf("delegate: %w", err)
		}

		return stepResult.Outputs, nil
	}

	return stepsCtx.ReadOutputValues(ctx, s.funcDesc.SpecOutputs())
}
