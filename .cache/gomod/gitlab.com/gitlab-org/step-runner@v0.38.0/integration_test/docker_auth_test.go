package integration_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/testutil"
)

func TestDockerAuth(t *testing.T) {
	t.Run("username auth produces docker config with auth entry", func(t *testing.T) {
		yaml := `
spec: {}
---
run:
  - name: set_auth
    func: builtin://docker/auth
    inputs:
      registry: registry.example.com
      username: user
      password: pass
`
		result, _, err := testutil.StepRunner(t).Run(yaml)
		require.NoError(t, err)
		require.Len(t, result.SubStepResults, 1)

		authOutput := result.SubStepResults[0].Outputs["auth"]
		require.NotNil(t, authOutput)
		auths := authOutput.GetStructValue().Fields["auths"].GetStructValue().Fields
		assert.Contains(t, auths, "registry.example.com")
	})

	t.Run("credential helper produces docker config with credHelpers entry", func(t *testing.T) {
		yaml := `
spec: {}
---
run:
  - name: set_auth
    func: builtin://docker/auth
    inputs:
      registry: 123456.dkr.ecr.us-east-1.amazonaws.com
      helper_name: ecr-login
`
		result, _, err := testutil.StepRunner(t).Run(yaml)
		require.NoError(t, err)
		require.Len(t, result.SubStepResults, 1)

		authOutput := result.SubStepResults[0].Outputs["auth"]
		require.NotNil(t, authOutput)
		credHelpers := authOutput.GetStructValue().Fields["credHelpers"].GetStructValue().Fields
		assert.Equal(t, "ecr-login", credHelpers["123456.dkr.ecr.us-east-1.amazonaws.com"].GetStringValue())
	})

	t.Run("store name produces docker config with credsStore set", func(t *testing.T) {
		yaml := `
spec: {}
---
run:
  - name: set_auth
    func: builtin://docker/auth
    inputs:
      store_name: osxkeychain
`
		result, _, err := testutil.StepRunner(t).Run(yaml)
		require.NoError(t, err)
		require.Len(t, result.SubStepResults, 1)

		authOutput := result.SubStepResults[0].Outputs["auth"]
		require.NotNil(t, authOutput)
		assert.Equal(t, "osxkeychain", authOutput.GetStructValue().Fields["credsStore"].GetStringValue())
	})

	t.Run("no auth method returns error", func(t *testing.T) {
		yaml := `
spec: {}
---
run:
  - name: set_auth
    func: builtin://docker/auth
    inputs: {}
`
		_, _, err := testutil.StepRunner(t).Run(yaml)
		require.ErrorContains(t, err, "provide one of username, helper name, or store name")
	})
}
