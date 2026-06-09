package function_test

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/function"
	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
	"gitlab.com/gitlab-org/step-runner/proto"
)

func TestFunctionFunctionNotFound(t *testing.T) {
	protoSpec := bldr.ProtoSpec().Build()
	protoDef := bldr.ProtoDef().WithFuncType("my-step").Build()
	funcDesc := bldr.FunctionDescriptor().WithSpec(protoSpec).WithDefinition(protoDef).Build()
	stepsCtx := bldr.StepsContext(t).Build()
	params := bldr.StepParams().Build()

	funcFinder := func(step string) (*proto.Spec, runner.StepFunc, error) {
		return nil, nil, fmt.Errorf("step not found")
	}

	step := function.NewBuiltin(runner.StepDefinedInGitLabJob, params, funcDesc, funcFinder)
	stepResult, err := step.Run(context.Background(), stepsCtx)
	require.Error(t, err)
	require.Equal(t, 3, int(stepResult.ExecResult.ExitCode))
	require.Equal(t, proto.StepResult_failure, stepResult.Status)
	require.Equal(t, []string{"my-step"}, stepResult.ExecResult.Command)
}

func TestStepFunctionPanic(t *testing.T) {
	protoSpec := bldr.ProtoSpec().Build()
	protoDef := bldr.ProtoDef().WithFuncType("my-step").Build()
	funcDesc := bldr.FunctionDescriptor().WithSpec(protoSpec).WithDefinition(protoDef).Build()
	stepsCtx := bldr.StepsContext(t).Build()
	params := bldr.StepParams().Build()

	funcFinder := func(step string) (*proto.Spec, runner.StepFunc, error) {
		return protoSpec, func(_ context.Context, _ runner.BuiltinContext) error {
			panic("something went wrong")
		}, nil
	}

	step := function.NewBuiltin(runner.StepDefinedInGitLabJob, params, funcDesc, funcFinder)
	stepResult, err := step.Run(t.Context(), stepsCtx)
	require.ErrorContains(t, err, "panic: something went wrong")
	require.ErrorContains(t, err, "goroutine")
	require.Equal(t, 1, int(stepResult.ExecResult.ExitCode))
	require.Equal(t, proto.StepResult_failure, stepResult.Status)
}

func TestFunctionRun(t *testing.T) {
	protoSpec := bldr.ProtoSpec().
		WithOutputSpec(map[string]*proto.Spec_Content_Output{"msg": {Type: proto.ValueType_string}}).
		Build()
	protoDef := bldr.ProtoDef().WithFuncType("my-step").Build()
	funcDesc := bldr.FunctionDescriptor().WithSpec(protoSpec).WithDefinition(protoDef).Build()
	stepsCtx := bldr.StepsContext(t).Build()
	params := bldr.StepParams().Build()

	stepFunction := func(ctx context.Context, builtinCtx runner.BuiltinContext) error {
		err := os.WriteFile(builtinCtx.GetOutputFile(), []byte(`{"name":"msg","value":"hello world"}`), 0600)
		if err != nil {
			return fmt.Errorf("step func writing to step output: %w", err)
		}

		return nil
	}

	funcFinder := func(step string) (*proto.Spec, runner.StepFunc, error) { return protoSpec, stepFunction, nil }

	step := function.NewBuiltin(runner.StepDefinedInGitLabJob, params, funcDesc, funcFinder)
	stepResult, err := step.Run(t.Context(), stepsCtx)
	require.NoError(t, err)
	require.Equal(t, 0, int(stepResult.ExecResult.ExitCode))
	require.Equal(t, proto.StepResult_success, stepResult.Status)
	require.Equal(t, "hello world", stepResult.Outputs["msg"].GetStringValue())
}
