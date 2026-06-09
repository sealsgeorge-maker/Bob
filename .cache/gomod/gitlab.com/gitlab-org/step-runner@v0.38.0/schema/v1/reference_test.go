package schema

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"gitlab.com/gitlab-org/step-runner/proto"
)

func TestGitReferenceUnmarshal(t *testing.T) {
	input := `{
		"dir": "/steps/step_a",
		"rev": "v2",
		"url": "gitlab.com/project",
		"file": "/path/to/file" }`

	var ref GitReference
	require.NoError(t, yaml.Unmarshal([]byte(input), &ref))
	require.Equal(t, "/steps/step_a", *ref.Dir)
	require.Equal(t, "v2", ref.Rev)
	require.Equal(t, "gitlab.com/project", ref.Url)
	require.Equal(t, "/path/to/file", *ref.File)
}

func TestOCIReferenceUnmarshal(t *testing.T) {
	input := `{
		"registry": "registry.gitlab.com",
		"repository": "group/project/image",
		"tag": "3.0.0",
		"dir": "/path/to/step",
		"file": "func.yml" }`

	var ref OCIReference
	require.NoError(t, yaml.Unmarshal([]byte(input), &ref))
	require.Equal(t, "registry.gitlab.com", ref.Registry)
	require.Equal(t, "group/project/image", ref.Repository)
	require.Equal(t, "3.0.0", ref.Tag)
	require.Equal(t, "/path/to/step", *ref.Dir)
	require.Equal(t, "func.yml", *ref.File)
}

func TestReferenceCustomMethods(t *testing.T) {
	myStep := "my_step"

	cases := []struct {
		name    string
		compact string
		block   string
		wantRef any
	}{{
		name:    "short reference",
		compact: `{"name":"my_step","step":"gitlab.com/components/script@v1"}`,
		block:   `{name: my_step, func: gitlab.com/components/script@v1}`,
		wantRef: "gitlab.com/components/script@v1",
	}, {
		name:    "long simple git reference",
		compact: `{"name":"my_step","step":{"git":{"url":"gitlab.com/components/script","rev":"v1"}}}`,
		block: `
name: my_step
func:
  git:
    url:    gitlab.com/components/script
    rev: v1
`,
		wantRef: &Reference{Git: NewGitReference("gitlab.com/components/script", "v1")},
	}, {
		name:    "long git reference with dir",
		compact: `{"name":"my_step","step":{"git":{"url":"gitlab.com/components/script","dir":"bash","rev":"v1"}}}`,
		block: `
name: my_step
func:
  git:
    url:    gitlab.com/components/script
    dir:    bash
    rev: v1
`,
		wantRef: &Reference{
			Git: NewGitReference("gitlab.com/components/script", "v1", GitRefDir("bash")),
		},
	}, {
		name:    "long one-line git reference with dir",
		compact: `{"name":"my_step","step":{"git":{"url":"gitlab.com/components/script","dir":"bash","rev":"v1"}}}`,
		block:   `{name: my_step, func: {git: {url: gitlab.com/components/script, dir: bash, rev: v1}}}`,
		wantRef: &Reference{
			Git: NewGitReference("gitlab.com/components/script", "v1", GitRefDir("bash")),
		},
	}, {
		name: "oci reference",
		compact: `
{
  "name": "my_step",
  "step": {
    "oci": {
      "registry":"registry.gitlab.com",
      "repository":"project/my-repository",
      "tag":"latest"
    }
  }
}
`,
		block: `
name: my_step
func:
  oci:
    registry: registry.gitlab.com
    repository: project/my-repository
    tag: latest
`,
		wantRef: &Reference{OCI: &OCIReference{
			Registry:   "registry.gitlab.com",
			Repository: "project/my-repository",
			Tag:        "latest",
		}},
	}}

	data, err := os.ReadFile("step.json")
	require.NoError(t, err)
	stepsSchema := mustCompileString("step.json", string(data))

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			step := Step{Name: &myStep, Func: tc.wantRef}
			check(t, []byte(tc.compact), step, stepsSchema)
			check(t, []byte(tc.block), step, stepsSchema)
		})
	}
}

func TestReferenceValidation(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		wantErr string
	}{{
		name:    "supplying neither git or oci",
		input:   `{}`,
		wantErr: "field git: or oci: required",
	}, {
		name: "supplying both git and oci",
		input: `
{
  "git": {
    "url":"gitlab.com/components/script",
    "rev":"v1"
  },
  "oci": {
    "registry":"registry.gitlab.com",
    "repository":"components/my-program",
    "tag":"1.0.0"
  }
}
`,
		wantErr: "cannot use both git: and oci: fields, please specify only one function source",
	}, {
		name:    "git missing rev",
		input:   `{"git": {"url": "gitlab.com/project"}}`,
		wantErr: "field rev in git: required",
	}, {
		name:    "git missing url",
		input:   `{"git": {"rev": "v2"}}`,
		wantErr: "field url in git: required",
	}, {
		name:    "oci missing registry",
		input:   `{"oci": {"repository": "group/project/image", "tag": "3.0.0"}}`,
		wantErr: "field registry in oci: required",
	}, {
		name:    "oci missing repository",
		input:   `{"oci": {"registry": "registry.gitlab.com/project", "tag": "3.0.0"}}`,
		wantErr: "field repository in oci: required",
	}, {
		name:    "oci missing tag",
		input:   `{"oci": {"registry": "registry.gitlab.com/project", "repository": "group/project/image"}}`,
		wantErr: "field tag in oci: required",
	}}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var ref Reference
			require.NoError(t, yaml.Unmarshal([]byte(tc.input), &ref))
			name := "my_step"
			step := &Step{Name: &name, Func: &ref}
			err := step.validate()
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

func TestCompileOCI(t *testing.T) {
	t.Run("compiles OCI reference", func(t *testing.T) {
		dir := "my_step"
		filename := "func.yml"

		ref := &Reference{OCI: &OCIReference{
			Registry:   "registry.gitlab.com",
			Repository: "project/my-repository",
			Tag:        "latest",
			Dir:        &dir,
			File:       &filename,
		}}

		stepRef, err := ref.compile()
		require.NoError(t, err)
		require.Equal(t, proto.StepReferenceProtocol_oci, stepRef.Protocol)
		require.Equal(t, "registry.gitlab.com", stepRef.Registry)
		require.Equal(t, "project/my-repository", stepRef.Repository)
		require.Equal(t, "latest", stepRef.Tag)

		// nolint:staticcheck // SA1019
		require.Equal(t, "my_step", strings.Join(stepRef.Path, "/"))
	})
}
