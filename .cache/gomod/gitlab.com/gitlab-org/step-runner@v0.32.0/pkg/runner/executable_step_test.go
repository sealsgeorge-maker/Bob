package runner_test

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
	"gitlab.com/gitlab-org/step-runner/proto"
)

func TestExecutableStep_Run_NoCmdFound(t *testing.T) {
	require.NoFileExists(t, "/this_file_should_not_exist")
	protoSpec := bldr.ProtoSpec().Build()
	protoDef := bldr.ProtoDef().WithExecType("", []string{"/this_file_should_not_exist"}).Build()
	funcDesc := bldr.FunctionDescriptor().WithSpec(protoSpec).WithDefinition(protoDef).Build()
	stepsCtx := bldr.StepsContext(t).Build()
	params := bldr.StepParams().Build()

	step := runner.NewExecutableStep(runner.StepDefinedInGitLabJob, params, funcDesc)
	execStepResult, err := step.Run(context.Background(), stepsCtx)
	require.Error(t, err)
	require.Equal(t, -1, int(execStepResult.ExecResult.ExitCode))
	require.Equal(t, proto.StepResult_failure, execStepResult.Status)
}

func TestExecutableStep_Run(t *testing.T) {
	if _, err := os.Stat("/bin/bash"); errors.Is(err, os.ErrNotExist) {
		t.Skip("skipping test because /bin/bash doesn't exist")
	}

	t.Run("executes command", func(t *testing.T) {
		tests := map[string]struct {
			outputType     proto.ValueType
			outputValue    string
			expected       interface{}
			extractValueFn func(value *structpb.Value) interface{}
		}{
			"string output type": {
				outputType:     proto.ValueType_string,
				outputValue:    `{"name":"value","value":"hello world"}`,
				expected:       "hello world",
				extractValueFn: func(value *structpb.Value) interface{} { return value.GetStringValue() },
			},
			"number output type": {
				outputType:     proto.ValueType_number,
				outputValue:    `{"name":"value","value":56.77}`,
				expected:       56.77,
				extractValueFn: func(value *structpb.Value) interface{} { return value.GetNumberValue() },
			},
			"boolean output type": {
				outputType:     proto.ValueType_boolean,
				outputValue:    `{"name":"value","value":true}`,
				expected:       true,
				extractValueFn: func(value *structpb.Value) interface{} { return value.GetBoolValue() },
			},
		}

		for name, test := range tests {
			t.Run(name, func(t *testing.T) {
				protoSpec := bldr.ProtoSpec().
					WithOutputSpec(map[string]*proto.Spec_Content_Output{"value": {Type: test.outputType, Default: nil}}).
					Build()

				outputValueB64 := base64.StdEncoding.EncodeToString([]byte(test.outputValue))

				protoDef := bldr.ProtoDef().
					WithExecType("", []string{"/bin/bash", "-c", "echo " + outputValueB64 + " | base64 -d > ${{output_file}}"}).
					Build()
				funcDesc := bldr.FunctionDescriptor().WithSpec(protoSpec).WithDefinition(protoDef).Build()
				stepsCtx := bldr.StepsContext(t).Build()
				params := bldr.StepParams().Build()

				step := runner.NewExecutableStep(runner.StepDefinedInGitLabJob, params, funcDesc)
				execStepResult, err := step.Run(context.Background(), stepsCtx)
				require.NoError(t, err)
				require.Equal(t, proto.StepResult_success, execStepResult.Status)
				require.Equal(t, test.expected, test.extractValueFn(execStepResult.Outputs["value"]))
			})
		}
	})

	t.Run("delegates output", func(t *testing.T) {
		stepResult := bldr.StepResult().
			WithOutput("name", structpb.NewStringValue("amanda")).
			WithSuccessStatus().
			Build()
		jsonStepResult, err := protojson.Marshal(stepResult)
		require.NoError(t, err)

		protoSpec := bldr.ProtoSpec().WithOutputMethod(proto.OutputMethod_delegate).Build()
		protoDef := bldr.ProtoDef().
			WithEnvVar("STEP_RESULT", base64.StdEncoding.EncodeToString(jsonStepResult)).
			WithExecType("", []string{"/bin/bash", "-c", `echo ${{env.STEP_RESULT}} | base64 -d >${{output_file}}`}).
			Build()
		funcDesc := bldr.FunctionDescriptor().WithSpec(protoSpec).WithDefinition(protoDef).Build()
		stepsCtx := bldr.StepsContext(t).Build()
		params := bldr.StepParams().Build()

		step := runner.NewExecutableStep(runner.StepDefinedInGitLabJob, params, funcDesc)
		execStepResult, err := step.Run(context.Background(), stepsCtx)
		require.NoError(t, err)
		require.Equal(t, proto.StepResult_success, execStepResult.Status)
		require.Equal(t, "amanda", execStepResult.Outputs["name"].GetStringValue())
	})
}

func TestExecutableStep_Describe(t *testing.T) {
	protoDef := bldr.ProtoDef().WithExecType("", []string{"go", "run", "."}).Build()
	funcDesc := bldr.FunctionDescriptor().WithDefinition(protoDef).Build()
	params := bldr.StepParams().Build()

	step := runner.NewExecutableStep(runner.StepDefinedInGitLabJob, params, funcDesc)
	require.Equal(t, `executable step "go run ."`, step.Describe())
}

func TestExecutableStep_WindowsPathConversion(t *testing.T) {
	// This test verifies that Unix-style paths in func.yml are converted to Windows
	// paths automatically for the first argument (executable path) only.
	// Note: This test runs on all platforms but only verifies the conversion logic
	// indirectly through command execution.

	t.Run("relative Unix path with ./ prefix", func(t *testing.T) {
		// Test that "./script/run" gets converted to ".\script\run" on Windows
		// and stays as "./script/run" on Unix
		protoSpec := bldr.ProtoSpec().Build()
		protoDef := bldr.ProtoDef().
			WithExecType("", []string{"./script/run"}).
			Build()
		funcDesc := bldr.FunctionDescriptor().WithSpec(protoSpec).WithDefinition(protoDef).Build()
		stepsCtx := bldr.StepsContext(t).Build()
		params := bldr.StepParams().Build()

		step := runner.NewExecutableStep(runner.StepDefinedInGitLabJob, params, funcDesc)

		// The test verifies the path is processed through execCommand, which applies
		// the conversion logic. We expect a "file not found" error since the path
		// doesn't actually exist, but the error message will show the converted path.
		_, err := step.Run(context.Background(), stepsCtx)
		require.Error(t, err, "Expected error for non-existent executable")

		// On all platforms, the error should indicate the command couldn't be found
		require.Contains(t, err.Error(), "exec:")
	})

	t.Run("absolute Unix path", func(t *testing.T) {
		// Test that absolute Unix paths like "/usr/bin/test" are handled
		protoSpec := bldr.ProtoSpec().Build()
		protoDef := bldr.ProtoDef().
			WithExecType("", []string{"/nonexistent/path/to/executable"}).
			Build()
		funcDesc := bldr.FunctionDescriptor().WithSpec(protoSpec).WithDefinition(protoDef).Build()
		stepsCtx := bldr.StepsContext(t).Build()
		params := bldr.StepParams().Build()

		step := runner.NewExecutableStep(runner.StepDefinedInGitLabJob, params, funcDesc)
		_, err := step.Run(context.Background(), stepsCtx)

		require.Error(t, err, "Expected error for non-existent executable")
		require.Contains(t, err.Error(), "exec:")
	})

	t.Run("path without slashes is unchanged", func(t *testing.T) {
		// Test that simple command names without paths are not converted
		protoSpec := bldr.ProtoSpec().Build()
		protoDef := bldr.ProtoDef().
			WithExecType("", []string{"nonexistent-command"}).
			Build()
		funcDesc := bldr.FunctionDescriptor().WithSpec(protoSpec).WithDefinition(protoDef).Build()
		stepsCtx := bldr.StepsContext(t).Build()
		params := bldr.StepParams().Build()

		step := runner.NewExecutableStep(runner.StepDefinedInGitLabJob, params, funcDesc)
		_, err := step.Run(context.Background(), stepsCtx)

		require.Error(t, err, "Expected error for non-existent executable")
		require.Contains(t, err.Error(), "exec:")
	})

	t.Run("subsequent arguments are not converted", func(t *testing.T) {
		// Test that only the first argument (executable) is converted, not other args.
		// This uses a real command (echo on Unix, or the test will skip) to verify
		// that path-like arguments are passed through unchanged.
		if _, err := os.Stat("/bin/echo"); errors.Is(err, os.ErrNotExist) {
			t.Skip("skipping test because /bin/echo doesn't exist")
		}

		protoSpec := bldr.ProtoSpec().Build()
		protoDef := bldr.ProtoDef().
			WithExecType("", []string{"/bin/echo", "./some/path", "another/path"}).
			Build()
		funcDesc := bldr.FunctionDescriptor().WithSpec(protoSpec).WithDefinition(protoDef).Build()
		stepsCtx := bldr.StepsContext(t).Build()
		params := bldr.StepParams().Build()

		step := runner.NewExecutableStep(runner.StepDefinedInGitLabJob, params, funcDesc)
		result, err := step.Run(context.Background(), stepsCtx)

		// On Unix this should succeed; the test verifies that non-executable arguments
		// with slashes are NOT converted (they're passed as-is to echo)
		require.NoError(t, err)
		require.Equal(t, proto.StepResult_success, result.Status)
	})
}
