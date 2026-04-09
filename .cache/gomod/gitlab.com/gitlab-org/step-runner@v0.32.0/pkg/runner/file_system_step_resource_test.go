package runner_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
)

func TestFileSystemStepResource_Fetch(t *testing.T) {
	t.Run("load step", func(t *testing.T) {
		tests := []struct {
			name             string
			compiledFilename string
			files            func(*bldr.FilesBuilder)
			expectErr        string
		}{
			{
				name:             "load from compiled filename",
				compiledFilename: "func.yml",
				files: func(builder *bldr.FilesBuilder) {
					builder.WriteFile("/path/to/step/func.yml", "spec:\n---\nexec: {command: [sh]}")
					builder.WriteFile("/path/to/step/step.yml", "dont-load-me")
				},
			},
			{
				name:             "load from legacy filename if compiled filename not found",
				compiledFilename: "func.yml",
				files: func(builder *bldr.FilesBuilder) {
					builder.WriteFile("/path/to/step/step.yml", "spec:\n---\nexec: {command: [sh]}")
				},
			},
			{
				name:             "no func or step file returns func.yml in message",
				compiledFilename: "func.yml",
				files:            func(builder *bldr.FilesBuilder) {},
				expectErr:        "func.yml:", // omitting rest of message because it's platform dependent
			},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				builder := bldr.Files(t)
				test.files(builder)
				workDir := builder.Build()

				view := bldr.InterpolationCtx().WithEnvVar("STEP_PATH", "path/to/step").Build()
				resource := runner.NewFileSystemStepResource(workDir, "${{env.STEP_PATH}}", test.compiledFilename)
				specDef, err := resource.Fetch(context.Background(), view)
				if test.expectErr != "" {
					require.Error(t, err)
					require.ErrorContains(t, err, test.expectErr)
				} else {
					require.NoError(t, err)
					require.Contains(t, specDef.ToProto().Definition.Exec.Command, "sh")
				}
			})
		}
	})

	t.Run("loads step using absolute step path", func(t *testing.T) {
		stepPath := bldr.Files(t).
			WriteFile("func.yml", "spec:\n---\nexec: {command: [sh]}").
			Build()

		view := bldr.InterpolationCtx().WithEnvVar("STEP_PATH", stepPath).Build()
		resource := runner.NewFileSystemStepResource(t.TempDir(), "${{env.STEP_PATH}}", "func.yml")
		specDef, err := resource.Fetch(context.Background(), view)
		require.NoError(t, err)
		require.Contains(t, specDef.ToProto().Definition.Exec.Command, "sh")
	})

	t.Run("loads step using relative step path", func(t *testing.T) {
		workDir := bldr.Files(t).
			WriteFile("my_func/func.yml", "spec:\n---\nexec: {command: [sh]}").
			Build()

		view := bldr.InterpolationCtx().WithEnvVar("FUNCS_DIR", "my_func").Build()
		resource := runner.NewFileSystemStepResource(workDir, "./${{env.FUNCS_DIR}}", "func.yml")
		specDef, err := resource.Fetch(context.Background(), view)
		require.NoError(t, err)
		require.Contains(t, specDef.ToProto().Definition.Exec.Command, "sh")
	})
}
