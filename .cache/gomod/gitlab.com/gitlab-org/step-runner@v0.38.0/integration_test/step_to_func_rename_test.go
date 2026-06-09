package integration

import (
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/testutil"
)

func TestStepReferenceSyntaxRename(t *testing.T) {
	yaml := `
spec: {}
---
run:
  - name: use_step_ref
    step: ./steps/secret_factory
    inputs:
      secret_override: "123"
  - name: use_func_ref
    func: ./steps/secret_factory
    inputs:
      secret_override: "abc"`

	result, _, err := testutil.StepRunner(t).Run(yaml)
	require.NoError(t, err)
	require.Len(t, result.SubStepResults, 2)
	require.Equal(t, "123", result.SubStepResults[0].Outputs["secret"].GetStringValue())
	require.Equal(t, "abc", result.SubStepResults[1].Outputs["secret"].GetStringValue())
}
