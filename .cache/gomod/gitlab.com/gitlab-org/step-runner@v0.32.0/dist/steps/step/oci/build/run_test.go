package build_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"

	"gitlab.com/gitlab-org/step-runner/dist/steps/step/oci/build"
	"gitlab.com/gitlab-org/step-runner/dist/steps/step/oci/internal"
	inputbldr "gitlab.com/gitlab-org/step-runner/dist/steps/step/oci/testutil/bldr"
)

func TestRun(t *testing.T) {
	t.Run("builds OCI step", func(t *testing.T) {
		workDir := bldr.Files(t).WriteFile("func.yml", "spec:\n---\nexec: {command: [sh]}").Build()
		buildInputs := inputbldr.Inputs().WithVersion("1.2.3").Build()

		globalCtx := bldr.GlobalContext(t).WithProjectDir(workDir).Build()
		stepsCtx := bldr.StepsContext(t).WithGlobalContext(globalCtx).WithInputs(buildInputs).Build()

		err := build.Run(t.Context(), stepsCtx)
		require.NoError(t, err)
		require.FileExists(t, filepath.Join(workDir, internal.ArchiveName))
		require.FileExists(t, stepsCtx.View().OutputFile)

		outputs := getOutputs(t, stepsCtx)
		require.Equal(t, "1.2.3", outputs["version"])
		require.Equal(t, internal.ArchiveName, outputs["archive"].(map[string]any)["name"])
		require.Equal(t, "sha256", outputs["digest"].(map[string]any)["algorithm"])
	})

	t.Run("builds OCI step with no common", func(t *testing.T) {
		workDir := bldr.Files(t).WriteFile("func.yml", "spec:\n---\nexec: {command: [sh]}").Build()
		buildInputs := inputbldr.Inputs().WithCommon(structpb.NewStructValue(nil)).Build()

		globalCtx := bldr.GlobalContext(t).WithProjectDir(workDir).Build()
		stepsCtx := bldr.StepsContext(t).WithGlobalContext(globalCtx).WithInputs(buildInputs).Build()

		err := build.Run(t.Context(), stepsCtx)
		require.NoError(t, err)
	})

	t.Run("fails to build OCI step with no version", func(t *testing.T) {
		workDir := bldr.Files(t).WriteFile("func.yml", "spec:\n---\nexec: {command: [sh]}").Build()
		buildInputs := inputbldr.Inputs().WithVersion("").Build()

		globalCtx := bldr.GlobalContext(t).WithProjectDir(workDir).Build()
		stepsCtx := bldr.StepsContext(t).WithGlobalContext(globalCtx).WithInputs(buildInputs).Build()

		err := build.Run(t.Context(), stepsCtx)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "does not conform to semver")
	})

	t.Run("fails to build OCI step with no platforms", func(t *testing.T) {
		workDir := bldr.Files(t).WriteFile("func.yml", "spec:\n---\nexec: {command: [sh]}").Build()

		buildInputs := inputbldr.Inputs().WithPlatforms(structpb.NewStructValue(nil)).Build()

		globalCtx := bldr.GlobalContext(t).WithProjectDir(workDir).Build()
		stepsCtx := bldr.StepsContext(t).WithGlobalContext(globalCtx).WithInputs(buildInputs).Build()

		err := build.Run(t.Context(), stepsCtx)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "must have at least one platform")
	})
}

func getOutputs(t *testing.T, stepsCtx *runner.StepsContext) map[string]any {
	outputs, err := stepsCtx.ReadOutputValues(t.Context(), build.Spec().Spec.Outputs)
	require.NoError(t, err)
	require.Contains(t, outputs, "version")
	require.Contains(t, outputs, "archive")
	require.Contains(t, outputs, "digest")

	return map[string]any{
		"version": outputs["version"].GetStringValue(),
		"archive": outputs["archive"].GetStructValue().AsMap(),
		"digest":  outputs["digest"].GetStructValue().AsMap(),
	}
}
