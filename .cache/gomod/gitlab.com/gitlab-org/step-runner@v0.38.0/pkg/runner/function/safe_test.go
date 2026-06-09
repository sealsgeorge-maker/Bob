package function_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/function"
	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
	"gitlab.com/gitlab-org/step-runner/proto"
)

// panickingFunction is a test double that panics when Run is called.
type panickingFunction struct {
	value any
}

func (f *panickingFunction) Describe() string { return "panicking function" }

func (f *panickingFunction) Run(_ context.Context, _ *runner.StepsContext) (*proto.StepResult, error) {
	panic(f.value)
}

// succeedingFunction returns a successful result.
type succeedingFunction struct{}

func (f *succeedingFunction) Describe() string { return "succeeding function" }

func (f *succeedingFunction) Run(_ context.Context, _ *runner.StepsContext) (*proto.StepResult, error) {
	return &proto.StepResult{Status: proto.StepResult_success}, nil
}

// failingFunction returns a normal error.
type failingFunction struct{}

func (f *failingFunction) Describe() string { return "failing function" }

func (f *failingFunction) Run(_ context.Context, _ *runner.StepsContext) (*proto.StepResult, error) {
	return &proto.StepResult{Status: proto.StepResult_failure}, errors.New("step failed")
}

func TestSafe(t *testing.T) {
	t.Run("recovers panic and returns failure with internal error", func(t *testing.T) {
		inner := &panickingFunction{value: "unexpected nil pointer"}
		safe := function.WithPanicRecovery(inner)

		result, err := safe.Run(t.Context(), bldr.StepsContext(t).Build())

		require.Error(t, err)
		assert.Equal(t, proto.StepResult_failure, result.Status)

		var ie *runner.StepRunnerError
		require.ErrorAs(t, err, &ie)
		assert.Contains(t, err.Error(), "panic in job execution: unexpected nil pointer")
		assert.Contains(t, err.Error(), "goroutine")
	})

	t.Run("recovers nil panic", func(t *testing.T) {
		inner := &panickingFunction{value: nil}
		safe := function.WithPanicRecovery(inner)

		result, err := safe.Run(t.Context(), bldr.StepsContext(t).Build())

		require.Error(t, err)
		assert.Equal(t, proto.StepResult_failure, result.Status)

		var ie *runner.StepRunnerError
		require.ErrorAs(t, err, &ie)
	})

	t.Run("passes through success unchanged", func(t *testing.T) {
		safe := function.WithPanicRecovery(&succeedingFunction{})

		result, err := safe.Run(t.Context(), bldr.StepsContext(t).Build())

		require.NoError(t, err)
		assert.Equal(t, proto.StepResult_success, result.Status)
	})

	t.Run("passes through error unchanged", func(t *testing.T) {
		safe := function.WithPanicRecovery(&failingFunction{})

		result, err := safe.Run(t.Context(), bldr.StepsContext(t).Build())

		require.Error(t, err)
		assert.Equal(t, proto.StepResult_failure, result.Status)
		assert.Equal(t, "step failed", err.Error())

		var ie *runner.StepRunnerError
		assert.False(t, errors.As(err, &ie))
	})

	t.Run("delegates Describe to inner function", func(t *testing.T) {
		safe := function.WithPanicRecovery(&succeedingFunction{})

		assert.Equal(t, "succeeding function", safe.Describe())
	})
}
