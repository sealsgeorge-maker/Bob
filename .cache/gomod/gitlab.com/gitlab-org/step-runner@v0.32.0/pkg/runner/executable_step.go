package runner

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"

	"gitlab.com/gitlab-org/step-runner/pkg/internal/expression"
	"gitlab.com/gitlab-org/step-runner/proto"
)

// ExecutableStep is a step that executes a command.
type ExecutableStep struct {
	loadedFrom StepReference
	params     *StepParams
	funcDesc   *FunctionDescriptor
}

func NewExecutableStep(loadedFrom StepReference, params *StepParams, funcDesc *FunctionDescriptor) *ExecutableStep {
	return &ExecutableStep{
		loadedFrom: loadedFrom,
		params:     params,
		funcDesc:   funcDesc,
	}
}

func (s *ExecutableStep) Describe() string {
	return fmt.Sprintf("executable step %q", strings.Join(s.funcDesc.ExecCommand(), " "))
}

func (s *ExecutableStep) Run(ctx context.Context, stepsCtx *StepsContext) (*proto.StepResult, error) {
	log.Notice(ctx, "Running step", "name", s.loadedFrom.Describe())

	result := NewStepResultBuilder(s.loadedFrom, s.params, s.funcDesc)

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

func (s *ExecutableStep) execCommand(ctx context.Context, stepsCtx *StepsContext) (*ExecResult, error) {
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

	cmd := exec.CommandContext(ctx, cmdArgs[0], cmdArgs[1:]...)
	cmd.Dir = workDir
	cmd.Env = stepsCtx.GetEnvList()
	cmd.Stdout, cmd.Stderr = stepsCtx.Pipe()

	err = cmd.Run()
	execResult := NewExecResult(cmd.Dir, cmd.Args, s.getExitCode(cmd))

	if err != nil {
		return execResult, err
	}

	return execResult, nil
}

func (s *ExecutableStep) determineWorkDir(stepsCtx *StepsContext) (string, error) {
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
func (s *ExecutableStep) getExitCode(cmd *exec.Cmd) int {
	if cmd.ProcessState != nil {
		return cmd.ProcessState.ExitCode()
	}

	return -1
}

func (s *ExecutableStep) readOutputs(ctx context.Context, stepsCtx *StepsContext) (map[string]*structpb.Value, error) {
	if s.funcDesc.IsDelegateOutputs() {
		stepResult, err := stepsCtx.ReadOutputStepResult(ctx)
		if err != nil {
			return nil, fmt.Errorf("delegate: %w", err)
		}

		return stepResult.Outputs, nil
	}

	return stepsCtx.ReadOutputValues(ctx, s.funcDesc.SpecOutputs())
}
