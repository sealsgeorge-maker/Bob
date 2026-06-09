package function

import (
	"context"
	"fmt"
	"os"
	"runtime/debug"

	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"
	"gitlab.com/gitlab-org/step-runner/proto"
)

// Builtin runs a registered builtin function by name.
type Builtin struct {
	loadedFrom     runner.StepReference
	params         *runner.StepParams
	funcDesc       *runner.FunctionDescriptor
	stepFuncFinder runner.StepFuncFinder
}

func NewBuiltin(loadedFrom runner.StepReference, params *runner.StepParams, funcDesc *runner.FunctionDescriptor, stepFuncFinder runner.StepFuncFinder) *Builtin {
	return &Builtin{
		loadedFrom:     loadedFrom,
		params:         params,
		funcDesc:       funcDesc,
		stepFuncFinder: stepFuncFinder,
	}
}

func (s *Builtin) Describe() string {
	return fmt.Sprintf("function step %q", s.funcDesc.FunctionName())
}

func (s *Builtin) Run(ctx context.Context, stepsCtx *runner.StepsContext) (*proto.StepResult, error) {
	log.Notice(ctx, "Running step", "name", s.loadedFrom.Describe())

	result := runner.NewStepResultBuilder(s.loadedFrom, s.params, s.funcDesc)

	if err := result.ObserveEnv(stepsCtx.ExpandAndApplyEnv(s.funcDesc.Env())); err != nil {
		return result.BuildFailure(), fmt.Errorf("expand step env: %w", err)
	}

	if err := result.ObserveExecutedCmd(s.exec(ctx, stepsCtx)); err != nil {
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

func (s *Builtin) exec(ctx context.Context, stepsCtx *runner.StepsContext) (*runner.ExecResult, error) {
	_, stepFunction, err := s.stepFuncFinder(s.funcDesc.FunctionName())
	if err != nil {
		return runner.NewExecResult("", []string{s.funcDesc.FunctionName()}, 3), err
	}

	workDir, err := os.Getwd()
	if err != nil {
		return runner.NewExecResult("", []string{s.funcDesc.FunctionName()}, 2), err
	}

	err = safelyInvoke(ctx, runner.NewBuiltinContext(stepsCtx), stepFunction)
	if err != nil {
		return runner.NewExecResult(workDir, []string{s.funcDesc.FunctionName()}, 1), err
	}

	return runner.NewExecResult(workDir, []string{s.funcDesc.FunctionName()}, 0), err
}

func safelyInvoke(ctx context.Context, builtinCtx runner.BuiltinContext, fn runner.StepFunc) (retErr error) {
	defer func() {
		if r := recover(); r != nil {
			retErr = fmt.Errorf("panic: %v\n%s", r, debug.Stack())
		}
	}()
	return fn(ctx, builtinCtx)
}

func (s *Builtin) readOutputs(ctx context.Context, stepsCtx *runner.StepsContext) (map[string]*structpb.Value, error) {
	if s.funcDesc.IsDelegateOutputs() {
		stepResult, err := stepsCtx.ReadOutputStepResult(ctx)
		if err != nil {
			return nil, fmt.Errorf("delegate: %w", err)
		}

		return stepResult.Outputs, nil
	}

	return stepsCtx.ReadOutputValues(ctx, s.funcDesc.SpecOutputs())
}
