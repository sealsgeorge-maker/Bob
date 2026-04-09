package schema

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/proto"
)

func TestShortReference_compileLocal(t *testing.T) {
	tests := []struct {
		name           string
		shortRef       shortReference
		expectPath     []string
		expectFilename string
	}{
		{
			name:           "using relative path",
			shortRef:       "./path/to/func.yml",
			expectPath:     []string{".", "path", "to"},
			expectFilename: "func.yml",
		},
		{
			name:           "using relative path without func.yml",
			shortRef:       "./path/to/step",
			expectPath:     []string{".", "path", "to", "step"},
			expectFilename: "func.yml",
		},
		{
			name:           "func.yml in current directory",
			shortRef:       "./func.yml",
			expectPath:     []string{"."},
			expectFilename: "func.yml",
		},
		{
			name:           "using absolute path",
			shortRef:       "/path/to/func.yml",
			expectPath:     []string{"/", "path", "to"},
			expectFilename: "func.yml",
		},
		{
			name:           "using absolute path without func.yml",
			shortRef:       "/path/to/step",
			expectPath:     []string{"/", "path", "to", "step"},
			expectFilename: "func.yml",
		},
		{
			name:           "using absolute path with slash suffix",
			shortRef:       "/path/to/step/",
			expectPath:     []string{"/", "path", "to", "step"},
			expectFilename: "func.yml",
		},
		{
			name:           "func.yml in root directory",
			shortRef:       "/func.yml",
			expectPath:     []string{"/"},
			expectFilename: "func.yml",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			protoStepRef, err := test.shortRef.compile()
			require.NoError(t, err)
			require.Equal(t, protoStepRef.Protocol, proto.StepReferenceProtocol_local)

			// nolint:staticcheck // SA1019
			require.Equal(t, test.expectPath, protoStepRef.Path)
			require.Equal(t, test.expectFilename, protoStepRef.Filename)
		})
	}
}

func TestShortReference_compileDynamic(t *testing.T) {
	t.Run("entire ref is expression", func(t *testing.T) {
		var shortRef shortReference = "${{steps.previous_step.outputs.download_dir}}"

		protoStepRef, err := shortRef.compile()
		require.NoError(t, err)
		require.Equal(t, proto.StepReferenceProtocol_dynamic, protoStepRef.Protocol)
		require.Equal(t, "${{steps.previous_step.outputs.download_dir}}", protoStepRef.Url)
	})

	t.Run("ref is part expression", func(t *testing.T) {
		var shortRef shortReference = "/path/to/some/steps/${{env.THE_STEP}}"

		protoStepRef, err := shortRef.compile()
		require.NoError(t, err)
		require.Equal(t, proto.StepReferenceProtocol_dynamic, protoStepRef.Protocol)
		require.Equal(t, "/path/to/some/steps/${{env.THE_STEP}}", protoStepRef.Url)
	})
}

func TestShortReference_compileOCI(t *testing.T) {
	tests := map[string]struct {
		input   shortReference
		want    *proto.Step_Reference
		wantErr bool
	}{
		"registry missing - uses default": {
			input:   "myrepo/myimage:v1.0",
			wantErr: true,
		},
		"registry with port included": {
			input: "myregistry.com:5000/myrepo/myimage:v2.0",
			want: &proto.Step_Reference{
				Protocol:   proto.StepReferenceProtocol_oci,
				Registry:   "myregistry.com:5000",
				Repository: "myrepo/myimage",
				Tag:        "v2.0",
				Path:       []string{},
				Filename:   "func.yml",
			},
			wantErr: false,
		},
		"tag missing - uses default": {
			input: "registry.gitlab.com/myrepo/myimage",
			want: &proto.Step_Reference{
				Protocol:   proto.StepReferenceProtocol_oci,
				Registry:   "registry.gitlab.com",
				Repository: "myrepo/myimage",
				Tag:        "latest",
				Path:       []string{},
				Filename:   "func.yml",
			},
			wantErr: false,
		},
		"file specified without path": {
			input: "registry.gitlab.com/myrepo/myimage:v1.0 custom.yml",
			want: &proto.Step_Reference{
				Protocol:   proto.StepReferenceProtocol_oci,
				Registry:   "registry.gitlab.com",
				Repository: "myrepo/myimage",
				Tag:        "v1.0",
				Path:       []string{},
				Filename:   "custom.yml",
			},
			wantErr: false,
		},
		"path specified without custom file": {
			input: "registry.gitlab.com/myrepo/myimage:v1.0 path/to/config",
			want: &proto.Step_Reference{
				Protocol:   proto.StepReferenceProtocol_oci,
				Registry:   "registry.gitlab.com",
				Repository: "myrepo/myimage",
				Tag:        "v1.0",
				Path:       []string{"path", "to", "config"},
				Filename:   "func.yml",
			},
			wantErr: false,
		},
		"neither path nor file specified": {
			input: "registry.gitlab.com/myrepo/myimage:v1.0",
			want: &proto.Step_Reference{
				Protocol:   proto.StepReferenceProtocol_oci,
				Registry:   "registry.gitlab.com",
				Repository: "myrepo/myimage",
				Tag:        "v1.0",
				Path:       []string{},
				Filename:   "func.yml",
			},
			wantErr: false,
		},
		"path and custom file specified": {
			input: "registry.gitlab.com/myrepo/myimage:v1.0 path/to/custom.yml",
			want: &proto.Step_Reference{
				Protocol:   proto.StepReferenceProtocol_oci,
				Registry:   "registry.gitlab.com",
				Repository: "myrepo/myimage",
				Tag:        "v1.0",
				Path:       []string{"path", "to"},
				Filename:   "custom.yml",
			},
			wantErr: false,
		},
		".yaml extension accepted": {
			input: "registry.gitlab.com/myrepo/myimage:v1.0 path/to/custom.yaml",
			want: &proto.Step_Reference{
				Protocol:   proto.StepReferenceProtocol_oci,
				Registry:   "registry.gitlab.com",
				Repository: "myrepo/myimage",
				Tag:        "v1.0",
				Path:       []string{"path", "to"},
				Filename:   "custom.yaml",
			},
			wantErr: false,
		},
		"deeply nested path with file": {
			input: "registry.gitlab.com/myrepo/myimage:v1.0 a/b/c/d/config.yml",
			want: &proto.Step_Reference{
				Protocol:   proto.StepReferenceProtocol_oci,
				Registry:   "registry.gitlab.com",
				Repository: "myrepo/myimage",
				Tag:        "v1.0",
				Path:       []string{"a", "b", "c", "d"},
				Filename:   "config.yml",
			},
			wantErr: false,
		},
		"full registry URL with tag and path": {
			input: "docker.io/library/nginx:alpine configs/nginx",
			want: &proto.Step_Reference{
				Protocol:   proto.StepReferenceProtocol_oci,
				Registry:   "index.docker.io",
				Repository: "library/nginx",
				Tag:        "alpine",
				Path:       []string{"configs", "nginx"},
				Filename:   "func.yml",
			},
			wantErr: false,
		},
		"localhost registry with port": {
			input: "localhost:8080/myimage:dev scripts/deploy.yml",
			want: &proto.Step_Reference{
				Protocol:   proto.StepReferenceProtocol_oci,
				Registry:   "localhost:8080",
				Repository: "myimage",
				Tag:        "dev",
				Path:       []string{"scripts"},
				Filename:   "deploy.yml",
			},
			wantErr: false,
		},
		"digest instead of tag": {
			input: "registry.gitlab.com/myrepo/myimage@sha256:abcd1234567890abcdef1234567890abcdef1234567890abcdef1234567890ab",
			want: &proto.Step_Reference{
				Protocol:   proto.StepReferenceProtocol_oci,
				Registry:   "registry.gitlab.com",
				Repository: "myrepo/myimage",
				Tag:        "sha256:abcd1234567890abcdef1234567890abcdef1234567890abcdef1234567890ab",
				Path:       []string{},
				Filename:   "func.yml",
			},
			wantErr: false,
		},
		"too many parts - should error": {
			input:   "myrepo/myimage:v1.0 path/to/file extra",
			want:    nil,
			wantErr: true,
		},
		"invalid image reference": {
			input:   ":::invalid:::",
			want:    nil,
			wantErr: true,
		},
		"single word path without extension": {
			input: "registry.gitlab.com/myrepo/myimage:v1.0 configs",
			want: &proto.Step_Reference{
				Protocol:   proto.StepReferenceProtocol_oci,
				Registry:   "registry.gitlab.com",
				Repository: "myrepo/myimage",
				Tag:        "v1.0",
				Path:       []string{"configs"},
				Filename:   "func.yml",
			},
			wantErr: false,
		},
		"empty path with just slash and file": {
			input: "registry.gitlab.com/myrepo/myimage:v1.0 /config.yml",
			want: &proto.Step_Reference{
				Protocol:   proto.StepReferenceProtocol_oci,
				Registry:   "registry.gitlab.com",
				Repository: "myrepo/myimage",
				Tag:        "v1.0",
				Path:       []string{},
				Filename:   "config.yml",
			},
			wantErr: false,
		},
		"trailing slash in path": {
			input: "registry.gitlab.com/myrepo/myimage:v1.0 path/to/",
			want: &proto.Step_Reference{
				Protocol:   proto.StepReferenceProtocol_oci,
				Registry:   "registry.gitlab.com",
				Repository: "myrepo/myimage",
				Tag:        "v1.0",
				Path:       []string{"path", "to"},
				Filename:   "func.yml",
			},
			wantErr: false,
		},
		"totally empty reference": {
			input:   "",
			want:    nil,
			wantErr: true,
		},
		"all spaces reference": {
			input:   "       ",
			want:    nil,
			wantErr: true,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := tc.input.compileOCI()

			if tc.wantErr {
				assert.Error(t, err)
				assert.Nil(t, got)
			} else {
				require.NoError(t, err)
				require.Equal(t, tc.want, got)
			}
		})
	}
}
