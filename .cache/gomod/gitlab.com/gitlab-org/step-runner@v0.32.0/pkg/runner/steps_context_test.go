package runner_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
	"gitlab.com/gitlab-org/step-runner/proto"
)

func TestStepsContext_ExpandAndApplyEnv(t *testing.T) {
	globalCtx := bldr.GlobalContext(t).Build()

	inputs := map[string]*structpb.Value{"name": structpb.NewStringValue("sally")}
	env := runner.NewEnvironment(map[string]string{"HOME": "/home"})

	stepsCtx, err := runner.NewStepsContext(globalCtx, "", inputs, env)
	require.NoError(t, err)

	_, err = stepsCtx.ExpandAndApplyEnv(map[string]string{"WORK_DIR": "/home/${{ inputs.name }}"})
	require.NoError(t, err)
	require.Equal(t, map[string]string{"HOME": "/home", "WORK_DIR": "/home/sally"}, stepsCtx.GetEnvs())
}

func TestStepsContext_View(t *testing.T) {
	t.Run("can access step outputs", func(t *testing.T) {
		stepResults := map[string]*proto.StepResult{
			"step.a": bldr.StepResult().WithOutput("name", structpb.NewStringValue("step_a")).Build(),
			"step.b": bldr.StepResult().WithOutput("name", structpb.NewStringValue("step_b")).Build(),
		}

		stepsCtx := bldr.StepsContext(t).WithStepResults(stepResults).Build()
		view := stepsCtx.View()

		require.Len(t, view.StepResults, 2)
		require.Equal(t, "step_a", view.StepResults["step.a"].Outputs["name"].GetStringValue())
		require.Equal(t, "step_b", view.StepResults["step.b"].Outputs["name"].GetStringValue())
	})
}

func TestStepsContext_GetInput(t *testing.T) {
	tests := []struct {
		name      string
		inputs    map[string]*structpb.Value
		inputName string
		kind      runner.Kind
		errorMsg  string
	}{
		{
			name:      "returns input",
			inputs:    map[string]*structpb.Value{"test_input": structpb.NewStringValue("test_value")},
			inputName: "test_input",
			kind:      runner.KindString,
		},
		{
			name:      "input not found",
			inputs:    map[string]*structpb.Value{},
			inputName: "unknown-input",
			kind:      runner.KindBool,
			errorMsg:  "input unknown-input: not found",
		},
		{
			name:      "kind mismatch",
			inputs:    map[string]*structpb.Value{"num_input": structpb.NewNumberValue(42.0)},
			inputName: "num_input",
			kind:      runner.KindString,
			errorMsg:  "input num_input: expected kind string, got number",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stepsCtx := bldr.StepsContext(t).WithInputs(test.inputs).Build()
			result, err := stepsCtx.GetInput(test.inputName, test.kind)

			if test.errorMsg == "" {
				require.NoError(t, err)
				require.Equal(t, test.inputs[test.inputName], result)
			} else {
				require.Error(t, err)
				require.Contains(t, err.Error(), test.errorMsg)
			}
		})
	}
}
