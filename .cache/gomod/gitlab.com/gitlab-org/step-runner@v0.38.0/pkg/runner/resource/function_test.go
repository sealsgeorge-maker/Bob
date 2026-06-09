package resource_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource"
	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
	"gitlab.com/gitlab-org/step-runner/proto"
)

func TestFetchingStepFunctionResource(t *testing.T) {
	spec := bldr.ProtoSpec().Build()

	stepFuncFinder := func(step string) (*proto.Spec, runner.StepFunc, error) {
		stepFunc := func(ctx context.Context, _ runner.BuiltinContext) error { return nil }
		return spec, stepFunc, nil
	}

	res := resource.NewFunction("my-step", stepFuncFinder)
	specDef, err := res.Fetch(t.Context(), bldr.InterpolationCtx().Build())
	require.NoError(t, err)
	require.Same(t, spec, specDef.ToProto().Spec)
	require.True(t, specDef.IsTypeFunction())
	require.Equal(t, "my-step", specDef.FunctionName())
}
