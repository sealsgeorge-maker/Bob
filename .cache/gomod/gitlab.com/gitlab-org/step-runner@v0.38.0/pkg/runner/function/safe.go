package function

import (
	"context"
	"runtime/debug"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/proto"
)

// Safe wraps a Function with panic recovery. If the inner function panics,
// the panic is recovered and returned as a failure result with an internal error.
type Safe struct {
	inner runner.Function
}

// WithPanicRecovery wraps fn so that panics during Run are recovered
// and returned as an internal error.
func WithPanicRecovery(fn runner.Function) *Safe {
	return &Safe{inner: fn}
}

func (s *Safe) Describe() string { return s.inner.Describe() }

// Run delegates to the inner function, recovering any panic as an internal error.
func (s *Safe) Run(ctx context.Context, stepsCtx *runner.StepsContext) (result *proto.StepResult, retErr error) {
	defer func() {
		if r := recover(); r != nil {
			result = &proto.StepResult{Status: proto.StepResult_failure}
			retErr = runner.NewStepRunnerError("panic in job execution: %v\n%s", r, debug.Stack())
		}
	}()
	return s.inner.Run(ctx, stepsCtx)
}
