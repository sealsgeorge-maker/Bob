package function

import (
	ctx "context"
	"fmt"

	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/internal/expression"
	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/proto"
)

// Steps runs a sequence of steps in order, accumulating their results.
type Steps struct {
	loadedFrom runner.StepReference
	params     *runner.StepParams
	funcDesc   *runner.FunctionDescriptor
	steps      []runner.Function
}

func NewSteps(loadedFrom runner.StepReference, params *runner.StepParams, funcDesc *runner.FunctionDescriptor, steps ...runner.Function) *Steps {
	return &Steps{
		loadedFrom: loadedFrom,
		params:     params,
		steps:      steps,
		funcDesc:   funcDesc,
	}
}

func (s *Steps) Describe() string {
	if len(s.steps) < 2 {
		return "sequence of steps"
	}

	return fmt.Sprintf("sequence of %d steps", len(s.steps))
}

func (s *Steps) Run(ctx ctx.Context, stepsCtx *runner.StepsContext) (*proto.StepResult, error) {
	result := runner.NewStepResultBuilder(s.loadedFrom, s.params, s.funcDesc)

	if err := result.ObserveEnv(stepsCtx.ExpandAndApplyEnv(s.funcDesc.Env())); err != nil {
		return result.BuildFailure(), fmt.Errorf("expand step env: %w", err)
	}

	cancelCtx, cancel := stepsCtx.JobCtrl().ListenCancel(ctx)
	defer cancel()

	for _, step := range s.steps {
		// short circuit step execution if job was cancelled.
		if cancelCtx.Err() != nil {
			return result.BuildFailure(), cancelCtx.Err()
		}

		stepResult, err := result.ObserveStepResult(step.Run(ctx, stepsCtx))
		stepsCtx.RecordResult(stepResult)

		if err != nil {
			return result.BuildFailure(), err // expose underlying step error (no need to wrap)
		}
	}

	if err := result.ObserveOutputs(s.readOutputs(stepsCtx, stepsCtx.StepResults())); err != nil {
		return result.BuildFailure(), fmt.Errorf("outputs: %w", err)
	}

	return result.Build(), nil
}

func (s *Steps) readOutputs(stepsCtx *runner.StepsContext, stepResults []*proto.StepResult) (map[string]*structpb.Value, error) {
	if s.funcDesc.IsDelegateOutputs() {
		return findOutputsWithName(s.funcDesc.DelegateTo(), stepResults)
	}

	return s.interpolateStepOutputs(stepsCtx)
}

func (s *Steps) interpolateStepOutputs(stepsCtx *runner.StepsContext) (map[string]*structpb.Value, error) {
	outputs := make(map[string]*structpb.Value)

	for k, v := range s.funcDesc.DefinitionOutputs() {
		res, err := expression.Expand(stepsCtx.View(), v)
		if err == nil {
			outputs[k] = res
		} else {
			return nil, fmt.Errorf("expand %q: %w", k, err)
		}
	}

	return outputs, nil
}

func findOutputsWithName(name string, results []*proto.StepResult) (map[string]*structpb.Value, error) {
	for _, s := range results {
		if s.Step != nil && s.Step.Name == name {
			return s.Outputs, nil
		}
	}

	return nil, fmt.Errorf("delegate: could not find step with name %q", name)
}
