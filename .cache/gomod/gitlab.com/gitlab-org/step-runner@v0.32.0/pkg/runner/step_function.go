package runner

import (
	"context"
	"fmt"
	"os"

	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"

	"gitlab.com/gitlab-org/step-runner/proto"
)

// StepFunction is a step that executes a step as a function. Only functions registered as steps can be called.
type StepFunction struct {
	loadedFrom     StepReference
	params         *StepParams
	funcDesc       *FunctionDescriptor
	stepFuncFinder StepFuncFinder
}

func NewStepFunction(loadedFrom StepReference, params *StepParams, funcDesc *FunctionDescriptor, stepFuncFinder StepFuncFinder) *StepFunction {
	return &StepFunction{
		loadedFrom:     loadedFrom,
		params:         params,
		funcDesc:       funcDesc,
		stepFuncFinder: stepFuncFinder,
	}
}

func (s *StepFunction) Describe() string {
	return fmt.Sprintf("function step %q", s.funcDesc.FunctionName())
}

func (s *StepFunction) Run(ctx context.Context, stepsCtx *StepsContext) (*proto.StepResult, error) {
	log.Notice(ctx, "Running step", "name", s.loadedFrom.Describe())

	result := NewStepResultBuilder(s.loadedFrom, s.params, s.funcDesc)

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

func (s *StepFunction) exec(ctx context.Context, stepsCtx *StepsContext) (*ExecResult, error) {
	_, stepFunction, err := s.stepFuncFinder(s.funcDesc.FunctionName())
	if err != nil {
		return NewExecResult("", []string{s.funcDesc.FunctionName()}, 3), err
	}

	workDir, err := os.Getwd()
	if err != nil {
		return NewExecResult("", []string{s.funcDesc.FunctionName()}, 2), err
	}

	err = stepFunction(ctx, stepsCtx)
	if err != nil {
		return NewExecResult(workDir, []string{s.funcDesc.FunctionName()}, 1), err
	}

	return NewExecResult(workDir, []string{s.funcDesc.FunctionName()}, 0), err
}

func (s *StepFunction) readOutputs(ctx context.Context, stepsCtx *StepsContext) (map[string]*structpb.Value, error) {
	if s.funcDesc.IsDelegateOutputs() {
		stepResult, err := stepsCtx.ReadOutputStepResult(ctx)
		if err != nil {
			return nil, fmt.Errorf("delegate: %w", err)
		}

		return stepResult.Outputs, nil
	}

	return stepsCtx.ReadOutputValues(ctx, s.funcDesc.SpecOutputs())
}
