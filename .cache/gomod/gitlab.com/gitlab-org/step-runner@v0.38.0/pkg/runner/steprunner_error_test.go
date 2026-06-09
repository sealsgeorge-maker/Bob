package runner_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
)

func TestNewStepRunnerError(t *testing.T) {
	err := runner.NewStepRunnerError("panic in %s: %v", "job execution", "nil pointer")

	assert.Equal(t, "panic in job execution: nil pointer", err.Error())

	var sre *runner.StepRunnerError
	require.ErrorAs(t, err, &sre)
	assert.Equal(t, "panic in job execution: nil pointer", sre.Error())
}

func TestNewStepRunnerError_NotStepRunnerError(t *testing.T) {
	plain := fmt.Errorf("normal failure")

	var sre *runner.StepRunnerError
	assert.False(t, errors.As(plain, &sre))
}
