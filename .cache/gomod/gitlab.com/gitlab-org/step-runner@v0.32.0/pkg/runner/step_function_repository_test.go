package runner_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
	"gitlab.com/gitlab-org/step-runner/proto"
)

func TestFindsRegisteredStepFunc(t *testing.T) {
	repo := runner.NewStepFunctionRepository()
	value := "function not called"

	spec := bldr.ProtoSpec().Build()
	stepFunc := func(ctx context.Context, stepsCtx *runner.StepsContext) error {
		value = "function was called"
		return nil
	}

	err := repo.Register("my-step", spec, stepFunc)
	require.NoError(t, err)

	foundSpec, foundStepFunc, err := repo.Find("my-step")
	require.NoError(t, err)
	require.Same(t, foundSpec, spec)
	require.NoError(t, foundStepFunc(t.Context(), bldr.StepsContext(t).Build()))
	require.Equal(t, value, "function was called")
}

func TestRegistrationErrors(t *testing.T) {
	tests := []struct {
		name        string
		step        string
		spec        *proto.Spec
		stepFunc    runner.StepFunc
		expectedErr string
	}{
		{
			name:        "missing step name",
			step:        "",
			spec:        bldr.ProtoSpec().Build(),
			stepFunc:    func(ctx context.Context, stepsCtx *runner.StepsContext) error { return nil },
			expectedErr: "register: function name cannot be empty",
		},
		{
			name:        "missing spec",
			step:        "my-step",
			spec:        nil,
			stepFunc:    func(ctx context.Context, stepsCtx *runner.StepsContext) error { return nil },
			expectedErr: `register: function spec is required for function "my-step"`,
		},
		{
			name:        "missing function function",
			step:        "my-step",
			spec:        bldr.ProtoSpec().Build(),
			stepFunc:    nil,
			expectedErr: `register: function implementation is required for function "my-step"`,
		},
		{
			name:        "function already registered",
			step:        "registered-step",
			spec:        bldr.ProtoSpec().Build(),
			stepFunc:    func(ctx context.Context, stepsCtx *runner.StepsContext) error { return nil },
			expectedErr: `register: function "registered-step" is already registered`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repo := runner.NewStepFunctionRepository()

			err := repo.Register("registered-step",
				bldr.ProtoSpec().Build(),
				func(ctx context.Context, stepsCtx *runner.StepsContext) error { return nil })
			require.NoError(t, err)

			err = repo.Register(test.step, test.spec, test.stepFunc)
			require.Error(t, err)
			require.Contains(t, err.Error(), test.expectedErr)
		})
	}
}

func TestFindErrors(t *testing.T) {
	repo := runner.NewStepFunctionRepository()

	_, _, err := repo.Find("unknown-step")
	require.Error(t, err)
	require.Contains(t, err.Error(), `find: function "unknown-step" is not registered`)
}
