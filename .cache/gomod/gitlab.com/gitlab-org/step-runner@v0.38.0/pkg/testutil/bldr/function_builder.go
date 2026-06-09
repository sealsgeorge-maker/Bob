package bldr

import (
	"context"
	"fmt"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/proto"
)

type StepBuilder struct {
	err              error
	stepResult       *proto.StepResult
	captureStepCtxFn func(*runner.StepsContext)
}

func Step() *StepBuilder {
	return &StepBuilder{
		stepResult:       StepResult().Build(),
		err:              nil,
		captureStepCtxFn: func(*runner.StepsContext) {},
	}
}

func (bldr *StepBuilder) WithRunReturnsStepResult(stepResult *proto.StepResult) *StepBuilder {
	bldr.stepResult = stepResult
	return bldr
}

func (bldr *StepBuilder) WithRunReturnsErr(err error) *StepBuilder {
	bldr.err = err
	return bldr
}

func (bldr *StepBuilder) WithCaptureStepsContext(captureStepCtxFn func(stepsCtx *runner.StepsContext)) *StepBuilder {
	bldr.captureStepCtxFn = captureStepCtxFn
	return bldr
}

func (bldr *StepBuilder) Build() *FixedResultFunction {
	return &FixedResultFunction{
		stepResult:       bldr.stepResult,
		err:              bldr.err,
		captureStepCtxFn: bldr.captureStepCtxFn,
	}
}

type FixedResultFunction struct {
	stepResult       *proto.StepResult
	err              error
	captureStepCtxFn func(stepsCtx *runner.StepsContext)
}

func (s *FixedResultFunction) Describe() string {
	return fmt.Sprintf("fixed result step %s", s.stepResult.Status)
}

func (s *FixedResultFunction) Run(_ context.Context, stepsCtx *runner.StepsContext) (*proto.StepResult, error) {
	s.captureStepCtxFn(stepsCtx)
	return s.stepResult, s.err
}
