package function_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/function"
	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
	"gitlab.com/gitlab-org/step-runner/proto"
)

func TestSteps_Describe(t *testing.T) {
	subStepA := bldr.Step().Build()
	subStepB := bldr.Step().Build()
	funcDesc := bldr.FunctionDescriptor().Build()
	params := bldr.StepParams().Build()

	steps := function.NewSteps(runner.StepDefinedInGitLabJob, params, funcDesc, subStepA, subStepB)
	require.Equal(t, "sequence of 2 steps", steps.Describe())
}

func TestSteps_Run(t *testing.T) {
	t.Run("sub-step succeeds", func(t *testing.T) {
		stepResult := bldr.StepResult().WithSuccessStatus().Build()
		subStep := bldr.Step().WithRunReturnsStepResult(stepResult).Build()
		stepsCtx := bldr.StepsContext(t).Build()
		funcDesc := bldr.FunctionDescriptor().Build()
		params := bldr.StepParams().Build()

		steps := function.NewSteps(runner.StepDefinedInGitLabJob, params, funcDesc, subStep)
		result, err := steps.Run(context.Background(), stepsCtx)
		require.NoError(t, err)
		require.NotNil(t, result)
		require.Equal(t, proto.StepResult_success, result.Status)
		require.Len(t, result.SubStepResults, 1)
		require.Equal(t, proto.StepResult_success, result.SubStepResults[0].Status)
	})

	t.Run("sub-step fails", func(t *testing.T) {
		err := fmt.Errorf("simulated.error")
		stepResult := bldr.StepResult().WithFailedStatus().Build()
		subStep := bldr.Step().WithRunReturnsStepResult(stepResult).WithRunReturnsErr(err).Build()
		stepsCtx := bldr.StepsContext(t).Build()
		funcDesc := bldr.FunctionDescriptor().Build()
		params := bldr.StepParams().Build()

		steps := function.NewSteps(runner.StepDefinedInGitLabJob, params, funcDesc, subStep)
		result, err := steps.Run(context.Background(), stepsCtx)
		require.Error(t, err)
		require.Equal(t, "simulated.error", err.Error())
		require.NotNil(t, result)
		require.Equal(t, proto.StepResult_failure, result.Status)
		require.Len(t, result.SubStepResults, 1)
		require.Equal(t, proto.StepResult_failure, result.SubStepResults[0].Status)
	})

	t.Run("interpolates outputs", func(t *testing.T) {
		subStep := bldr.Step().Build()
		stepsCtx := bldr.StepsContext(t).WithEnv("FOO", "BAR").Build()
		params := bldr.StepParams().Build()

		protoDef := bldr.ProtoDef().
			WithOutput("name", structpb.NewStringValue("name is ${{env.FOO}}")).
			Build()
		funcDesc := bldr.FunctionDescriptor().WithDefinition(protoDef).Build()

		steps := function.NewSteps(runner.StepDefinedInGitLabJob, params, funcDesc, subStep)
		result, err := steps.Run(context.Background(), stepsCtx)
		require.NoError(t, err)
		require.NotNil(t, result)
		require.Equal(t, "name is BAR", result.Outputs["name"].GetStringValue())
	})

	t.Run("cancellation between sub-steps short-circuits the sequence", func(t *testing.T) {
		jobCtrl := runner.NewJobCtrl(10 * time.Millisecond)
		globalCtx := bldr.GlobalContext(t).WithJobCtrl(jobCtrl).Build()
		stepsCtx := bldr.StepsContext(t).WithGlobalContext(globalCtx).Build()

		successResult := bldr.StepResult().WithSuccessStatus().Build()

		// sub-step A requests cancellation during its own execution, then
		// yields to give the ListenCancel goroutine time to propagate the
		// channel close into Steps.Run's cancelCtx before the loop re-enters.
		subStepA := bldr.Step().
			WithRunReturnsStepResult(successResult).
			WithCaptureStepsContext(func(*runner.StepsContext) {
				jobCtrl.RequestCancel()
				time.Sleep(50 * time.Millisecond)
			}).Build()

		bRan := false
		subStepB := bldr.Step().
			WithRunReturnsStepResult(successResult).
			WithCaptureStepsContext(func(*runner.StepsContext) { bRan = true }).
			Build()

		steps := function.NewSteps(
			runner.StepDefinedInGitLabJob,
			bldr.StepParams().Build(),
			bldr.FunctionDescriptor().Build(),
			subStepA, subStepB,
		)

		result, err := steps.Run(t.Context(), stepsCtx)

		require.ErrorIs(t, err, context.Canceled)
		require.Equal(t, proto.StepResult_failure, result.Status)
		require.False(t, bRan, "sub-step B must not run after cancellation")
		require.Len(t, result.SubStepResults, 1, "only sub-step A should have executed")
	})
}
