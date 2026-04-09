package oci_test

import (
	"errors"
	"os"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/stretchr/testify/assert"
	mock "github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"
)

func TestClient_Pull_Requires_Lookup(t *testing.T) {
	tests := map[string]struct {
		ref     string
		version *oci.Version
	}{
		"partial version reference": {
			ref:     "registry.example.com/my-image:2",
			version: oci.NewVersion(2, 1, 0, ""),
		},
		"more partial version reference": {
			ref:     "registry.example.com/my-image:2.1",
			version: oci.NewVersion(2, 1, 0, ""),
		},
		"sha1 reference ": {
			ref:     "registry.example.com/my-image@sha256:abcd1234567890abcdef1234567890abcdef1234567890abcdef1234567890ab",
			version: oci.NewVersion(2, 1, 0, ""),
		},
	}

	for tname, tt := range tests {
		t.Run(tname, func(t *testing.T) {
			mockStore := oci.NewMockImageStore(t)
			mockVersionLookup := oci.NewMockVersionLookup(t)
			client := oci.NewClient(mockStore, mockVersionLookup)

			ref, err := name.ParseReference(tt.ref)
			require.NoError(t, err)

			mockVersionLookup.On("Version", t.Context(), mock.Anything, ref).Return(tt.version, nil).Once()

			expectedRef := ref.Context().Tag(tt.version.String())
			expectedPath := "/path/to/versioned/image"
			mockStore.On("Fetch", t.Context(), mock.Anything, expectedRef).Return(expectedPath, nil).Once()

			result, err := client.Pull(t.Context(), os.LookupEnv, ref)
			require.NoError(t, err)
			assert.Equal(t, expectedPath, result)
		})
	}
}

func TestClient_Pull_Does_Not_Require_Lookup(t *testing.T) {
	tests := map[string]struct {
		ref string
	}{
		"full semver reference": {
			ref: "registry.example.com/my-image:1.2.3",
		},
		"full semver with release reference": {
			ref: "registry.example.com/my-image:1.2.3-rc-456",
		},
	}

	for tname, tt := range tests {
		t.Run(tname, func(t *testing.T) {
			mockStore := oci.NewMockImageStore(t)
			client := oci.NewClient(mockStore, nil)

			ref, err := name.ParseReference(tt.ref)
			require.NoError(t, err)

			expectedPath := "/path/to/versioned/image"
			mockStore.On("Fetch", t.Context(), mock.Anything, ref).Return(expectedPath, nil).Once()

			result, err := client.Pull(t.Context(), os.LookupEnv, ref)
			require.NoError(t, err)
			assert.Equal(t, expectedPath, result)
		})
	}
}

func TestClient_Pull_Failures(t *testing.T) {
	tests := map[string]struct {
		setup func(*testing.T, name.Reference, *oci.MockImageStore, *oci.MockVersionLookup)
	}{
		"Version fails": {
			setup: func(t *testing.T, ref name.Reference, _ *oci.MockImageStore, vl *oci.MockVersionLookup) {
				vl.On("Version", t.Context(), mock.Anything, ref).Return(nil, errors.New("POW!!!")).Once()
			},
		},
		"fetch fails": {
			setup: func(t *testing.T, ref name.Reference, is *oci.MockImageStore, vl *oci.MockVersionLookup) {
				v := oci.NewVersion(1, 2, 3, "")
				vl.On("Version", t.Context(), mock.Anything, ref).Return(v, nil).Once()
				is.On("Fetch", t.Context(), mock.Anything, ref.Context().Tag(v.String())).Return("", errors.New("POW!!!")).Once()
			},
		},
	}

	for tname, tt := range tests {
		t.Run(tname, func(t *testing.T) {
			mockStore := oci.NewMockImageStore(t)
			mockVersionLookup := oci.NewMockVersionLookup(t)
			client := oci.NewClient(mockStore, mockVersionLookup)

			ref, err := name.ParseReference("registry.example.com/my-image:1.2")
			require.NoError(t, err)

			tt.setup(t, ref, mockStore, mockVersionLookup)

			result, err := client.Pull(t.Context(), os.LookupEnv, ref)
			require.ErrorContains(t, err, "POW!!!")
			assert.Empty(t, result)
		})
	}
}
