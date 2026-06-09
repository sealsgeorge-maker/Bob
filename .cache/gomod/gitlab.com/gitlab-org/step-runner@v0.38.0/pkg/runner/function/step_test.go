package function_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/function"
	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
	"gitlab.com/gitlab-org/step-runner/proto"
)

func TestStep(t *testing.T) {
	t.Run("loads and executes step", func(t *testing.T) {
		stepResult := bldr.StepResult().WithSuccessStatus().Build()
		parser := &FixedStepParser{step: bldr.Step().WithRunReturnsStepResult(stepResult).Build()}

		stepRef := bldr.ProtoStep().Build()
		globalCtx := bldr.GlobalContext(t).Build()
		stepsCtx := bldr.StepsContext(t).Build()
		stepResource := bldr.StepResource().Build()
		step := function.NewStep(globalCtx, parser, stepRef, stepResource)
		stepResult, err := step.Run(t.Context(), stepsCtx)

		require.NoError(t, err)
		require.Equal(t, proto.StepResult_success, stepResult.Status)
	})

	t.Run("creates environment as extension of parent", func(t *testing.T) {
		var capturedStepsCtx *runner.StepsContext
		captureStepsCtx := func(stepsCtx *runner.StepsContext) {
			capturedStepsCtx = stepsCtx
		}

		parser := &FixedStepParser{step: bldr.Step().WithCaptureStepsContext(captureStepsCtx).Build()}

		stepRef := bldr.ProtoStep().WithEnvVar("KEY_A", "VAL_STEP_A").Build()
		globalCtx := bldr.GlobalContext(t).Build()
		stepsCtx := bldr.StepsContext(t).
			WithEnv("KEY_A", "VAL_PARENT_A").
			WithEnv("KEY_B", "VAL_PARENT_B").
			Build()
		stepResource := bldr.StepResource().Build()
		step := function.NewStep(globalCtx, parser, stepRef, stepResource)

		_, err := step.Run(t.Context(), stepsCtx)
		require.NoError(t, err)

		expectedEnv := map[string]string{"KEY_A": "VAL_STEP_A", "KEY_B": "VAL_PARENT_B"}
		require.Equal(t, expectedEnv, capturedStepsCtx.GetEnvs())
	})

	t.Run("errors when inputs are provided that are not defined", func(t *testing.T) {
		stepResult := bldr.StepResult().WithSuccessStatus().Build()
		parser := &FixedStepParser{step: bldr.Step().WithRunReturnsStepResult(stepResult).Build()}

		stepRef := bldr.ProtoStep().WithInput("not.defined", structpb.NewStringValue("123456789")).Build()
		globalCtx := bldr.GlobalContext(t).Build()
		stepsCtx := bldr.StepsContext(t).Build()
		stepResource := bldr.StepResource().Build()
		step := function.NewStep(globalCtx, parser, stepRef, stepResource)
		_, err := step.Run(t.Context(), stepsCtx)

		require.Error(t, err)
		require.Equal(t, `step "step-name": failed to load: function does not accept input with name "not.defined"`, err.Error())
	})
}

type FixedStepParser struct {
	step runner.Function
}

func (c *FixedStepParser) Parse(_ *runner.GlobalContext, _ *runner.FunctionDescriptor, _ *runner.StepParams, _ runner.StepReference) (runner.Function, error) {
	return c.step, nil
}
