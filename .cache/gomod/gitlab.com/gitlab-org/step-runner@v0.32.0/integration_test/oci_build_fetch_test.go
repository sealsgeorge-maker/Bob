package integration_test

import (
	"encoding/base64"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/testutil"
	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
	"gitlab.com/gitlab-org/step-runner/proto"
)

func TestCanBuildAndFetchAnImage(t *testing.T) {
	registry := bldr.StartOCIRegistryServer(t, bldr.WithRequireAuth("fred", "c0d3_n1nj4"))

	stepYml := `
spec:
  inputs:
    read_file:
      type: string
---
exec:
  command: [cat, "${{step_dir}}/${{inputs.read_file}}"]`

	baseDir := bldr.Files(t).
		WriteFile("func.yml", stepYml).
		WriteFile("files/templates_dir/message_a", "Hello, A!\n").
		WriteFile("files/templates_dir/message_b", "Hello, B!\n").
		Build()

	testStep := `
spec:
---
run:
  - name: build_image
    func: builtin://function/oci/build
    inputs:
      version: 1.2.3
      common:
        files:
          func.yml: func.yml
      platforms:
        ${{ env.OS }}/${{ env.ARCH }}:  
          files:
            files/templates_dir: /app/files/templates
  - name: promote_image
    func: builtin://function/oci/publish
    inputs:
      archive: ${{ steps.build_image.outputs.archive.name }}
      to_repository: ${{ vars.CI_REGISTRY }}/promoted-img
  - name: run_promoted_image_long_ref
    func:
      oci:
        registry: ${{ vars.CI_REGISTRY }}
        repository: promoted-img
        tag: "1"
    inputs:
      read_file: app/files/templates/message_a
  - name: run_promoted_image_short_ref
    func: "${{ vars.CI_REGISTRY }}/promoted-img:1"
    inputs:
      read_file: app/files/templates/message_b`

	userPass := base64.StdEncoding.EncodeToString([]byte("fred:c0d3_n1nj4"))

	res, logs, err := testutil.StepRunner(t).
		WithDebugLogs().
		WithJobKeyVal("CI_PROJECT_DIR", baseDir).
		WithJobKeyVal("CI_REGISTRY", registry.Address()).
		WithEnvKeyVal("OS", bldr.OCIPlatform.ThisPlatform.OS).
		WithEnvKeyVal("ARCH", bldr.OCIPlatform.ThisPlatform.Architecture).
		WithEnvKeyVal("DOCKER_AUTH_CONFIG", fmt.Sprintf(`{"auths":{"%s":{"auth":"%s"}}}`, registry.Address(), userPass)).
		Run(testStep)
	require.NoError(t, err)
	assert.Equal(t, res.Status, proto.StepResult_success)
	assert.Len(t, res.SubStepResults, 4)
	assert.Equal(t, res.SubStepResults[0].Step.Name, "build_image")
	assert.Equal(t, res.SubStepResults[1].Step.Name, "promote_image")
	assert.Equal(t, res.SubStepResults[2].Step.Name, "run_promoted_image_long_ref")
	assert.Equal(t, res.SubStepResults[3].Step.Name, "run_promoted_image_short_ref")

	// build step
	require.Contains(t, logs, "Running step name=build_image")

	// promote step
	require.Contains(t, logs, "Running step name=promote_image")

	// run promoted step (long ref)
	require.Contains(t, logs, "Running step name=run_promoted_image_long_ref")
	require.Contains(t, logs, "Hello, A!")

	// run promoted step (short ref)
	require.Contains(t, logs, "Running step name=run_promoted_image_short_ref")
	require.Contains(t, logs, "Hello, B!")
}
