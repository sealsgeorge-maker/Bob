package build_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/dist/steps/step/oci/internal/build"
)

func TestParseInputs(t *testing.T) {
	projectDir := "blammo"

	t.Run("common artifacts", func(t *testing.T) {
		t.Run("parses files", func(t *testing.T) {
			commonJSON := `{"files": {"func.yml": "func.yml", " files/templates ": " /templates "}}`
			inputs, err := build.ParseCommon(commonJSON, projectDir)
			require.NoError(t, err)
			require.Len(t, inputs, 2)
			require.Equal(t, filepath.Join("blammo", "files", "templates"), inputs[0].Src)
			require.Equal(t, "/templates", inputs[0].Dst)
			require.Equal(t, filepath.Join("blammo", "func.yml"), inputs[1].Src)
			require.Equal(t, "func.yml", inputs[1].Dst)
		})

		t.Run("trims space", func(t *testing.T) {
			inputs, err := build.ParseCommon(`{"files": {"  func.yml  ": "  func.yml  "}}`, projectDir)
			require.NoError(t, err)
			require.Len(t, inputs, 1)
			require.Equal(t, filepath.Join("blammo", "func.yml"), inputs[0].Src)
			require.Equal(t, "func.yml", inputs[0].Dst)
		})

		t.Run("can be empty", func(t *testing.T) {
			inputs, err := build.ParseCommon(`{}`, projectDir)
			require.NoError(t, err)
			require.Len(t, inputs, 0)
		})

		t.Run("can have no files", func(t *testing.T) {
			inputs, err := build.ParseCommon(`{"files": {}}`, projectDir)
			require.NoError(t, err)
			require.Len(t, inputs, 0)
		})

		t.Run("errors", func(t *testing.T) {
			tests := []struct {
				name       string
				commonJSON string
				expectErr  string
			}{
				{
					name:       "invalid JSON",
					commonJSON: `{`,
					expectErr:  "unexpected end of JSON input",
				},
				{
					name:       "keys other than files",
					commonJSON: `{"filess": {"func.yml": "func.yml"}}`,
					expectErr:  `json: unknown field "filess"`,
				},
				{
					name:       "empty src path",
					commonJSON: `{"files": {"": "func.yml"}}`,
					expectErr:  `empty source path: "": "func.yml"`,
				},
				{
					name:       "empty dst path",
					commonJSON: `{"files": {"func.yml": ""}}`,
					expectErr:  `empty destination path: "func.yml": ""`,
				},
				{
					name:       "includes variant",
					commonJSON: `{"variant": "v7", "files": {"func.yml": "func.yml"}}`,
					expectErr:  `json: unknown field "variant"`,
				},
				{
					name:       "includes os.features",
					commonJSON: `{"os.features": "win32k", "files": {"func.yml": "func.yml"}}`,
					expectErr:  `json: unknown field "os.features"`,
				},
				{
					name:       "includes os.version",
					commonJSON: `{"os.version": "10.0.26100.3476", "files": {"func.yml": "func.yml"}}`,
					expectErr:  `json: unknown field "os.version"`,
				},
				{
					name:       "includes features",
					commonJSON: `{"features": "gpu", "files": {"func.yml": "func.yml"}}`,
					expectErr:  `json: unknown field "features"`,
				},
			}

			for _, test := range tests {
				t.Run(test.name, func(t *testing.T) {
					_, err := build.ParseCommon(test.commonJSON, projectDir)
					require.Error(t, err)
					require.Contains(t, err.Error(), test.expectErr)
				})
			}
		})
	})

	t.Run("platform artifacts", func(t *testing.T) {
		t.Run("parses platform", func(t *testing.T) {
			platformsJSON := `{"linux/amd64": {"files": {"my_program": "run"}}}`
			inputs, err := build.ParsePlatforms(platformsJSON, projectDir)
			require.NoError(t, err)
			require.Len(t, inputs, 1)
			require.Equal(t, "linux", inputs[0].Platform.OS)
			require.Equal(t, "amd64", inputs[0].Platform.Architecture)
			require.Empty(t, inputs[0].Platform.Variant)
			require.Empty(t, inputs[0].Platform.OSVersion)
			require.Empty(t, inputs[0].Platform.OSFeatures)
			require.Empty(t, inputs[0].Platform.Features)
			require.Equal(t, filepath.Join("blammo", "my_program"), inputs[0].Src)
			require.Equal(t, "run", inputs[0].Dst)
		})

		t.Run("parses optional platform details", func(t *testing.T) {
			platformsJSON := `{
"windows/arm64": {
  "variant": "v7", 
  "os.version": "10.0.26100.3476", 
  "os.features": ["win32k"], 
  "features": ["gpu"], 
  "files": {"func.yml": "func.yml"}
}}`
			inputs, err := build.ParsePlatforms(platformsJSON, projectDir)
			require.NoError(t, err)
			require.Len(t, inputs, 1)
			require.Equal(t, "windows", inputs[0].Platform.OS)
			require.Equal(t, "arm64", inputs[0].Platform.Architecture)
			require.Equal(t, "v7", inputs[0].Platform.Variant)
			require.Equal(t, "10.0.26100.3476", inputs[0].Platform.OSVersion)
			require.Equal(t, []string{"win32k"}, inputs[0].Platform.OSFeatures)
			require.Equal(t, []string{"gpu"}, inputs[0].Platform.Features)
		})

		t.Run("trims space", func(t *testing.T) {
			platformsJSON := `{" linux / amd64 ": {"variant":" v8 ", "files": {"my_program": "run"}}}`
			inputs, err := build.ParsePlatforms(platformsJSON, projectDir)
			require.NoError(t, err)
			require.Len(t, inputs, 1)
			require.Equal(t, "linux", inputs[0].Platform.OS)
			require.Equal(t, "amd64", inputs[0].Platform.Architecture)
			require.Equal(t, "v8", inputs[0].Platform.Variant)
		})

		t.Run("parses many platforms", func(t *testing.T) {
			platformsJSON := `{"linux/arm64": {"files": {"amd_run": "run"}}, "linux/amd64": {"files": {"arm_run": "run"}}}`
			inputs, err := build.ParsePlatforms(platformsJSON, projectDir)
			require.NoError(t, err)
			require.Len(t, inputs, 2)
		})

		t.Run("errors", func(t *testing.T) {
			tests := []struct {
				name          string
				platformsJSON string
				expectErr     string
			}{
				{
					name:          "invalid JSON",
					platformsJSON: `{`,
					expectErr:     "unexpected end of JSON input",
				},
				{
					name:          "no platforms",
					platformsJSON: `{}`,
					expectErr:     `must have at least one platform`,
				},
				{
					name:          "missing architecture",
					platformsJSON: `{"linux": {"files": {"func.yml": "func.yml"}}}`,
					expectErr:     `invalid platform os/arch: linux`,
				},
				{
					name:          "too many slashes",
					platformsJSON: `{"linux/amd64/v7": {"files": {"func.yml": "func.yml"}}}`,
					expectErr:     `invalid platform os/arch: linux/amd64/v7`,
				},
				{
					name:          "keys other than files",
					platformsJSON: `{"linux/amd64": {"filess": {"func.yml": "func.yml"}}}`,
					expectErr:     `json: unknown field "filess"`,
				},
				{
					name:          "same platform defined more than once",
					platformsJSON: `{"linux/amd64": {"files": {"func.yml": "func.yml"}}, "  linux/amd64  ": {"files": {"func.yml": "func.yml"}}}`,
					expectErr:     `platform "linux/amd64" defined more than once`,
				},
			}

			for _, test := range tests {
				t.Run(test.name, func(t *testing.T) {
					_, err := build.ParsePlatforms(test.platformsJSON, projectDir)
					require.Error(t, err)
					require.Contains(t, err.Error(), test.expectErr)
				})
			}
		})
	})
}
