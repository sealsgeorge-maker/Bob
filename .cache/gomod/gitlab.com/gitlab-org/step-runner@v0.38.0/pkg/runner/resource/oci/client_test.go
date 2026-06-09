package oci_test

import (
	"errors"
	"os"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/stretchr/testify/assert"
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
			expectedPath := "/path/to/versioned/image"
			store := &fakeImageStore{path: expectedPath}
			versionLookup := &fakeVersionLookup{version: tt.version}
			client := oci.NewClient(store, versionLookup)

			ref, err := name.ParseReference(tt.ref)
			require.NoError(t, err)

			result, err := client.Pull(t.Context(), os.LookupEnv, ref)
			require.NoError(t, err)
			assert.Equal(t, expectedPath, result)

			// Fetch must receive the fully-qualified ref (re-tagged with the looked-up version),
			// not the original partial ref.
			require.NotNil(t, store.receivedRef)
			assert.Equal(t, tt.version.String(), store.receivedRef.Identifier())
			assert.NotNil(t, store.receivedLookup, "lookupEnv must be forwarded to Fetch")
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
			expectedPath := "/path/to/versioned/image"
			store := &fakeImageStore{path: expectedPath}
			client := oci.NewClient(store, nil)

			ref, err := name.ParseReference(tt.ref)
			require.NoError(t, err)

			result, err := client.Pull(t.Context(), os.LookupEnv, ref)
			require.NoError(t, err)
			assert.Equal(t, expectedPath, result)

			// Fetch must receive the same fully-qualified ref that was passed in.
			require.NotNil(t, store.receivedRef)
			assert.Equal(t, ref.String(), store.receivedRef.String())
			assert.NotNil(t, store.receivedLookup, "lookupEnv must be forwarded to Fetch")
		})
	}
}

func TestClient_Pull_Failures(t *testing.T) {
	tests := map[string]struct {
		store         *fakeImageStore
		versionLookup *fakeVersionLookup
	}{
		"Version fails": {
			store:         &fakeImageStore{},
			versionLookup: &fakeVersionLookup{err: errors.New("POW!!!")},
		},
		"fetch fails": {
			store:         &fakeImageStore{err: errors.New("POW!!!")},
			versionLookup: &fakeVersionLookup{version: oci.NewVersion(1, 2, 3, "")},
		},
	}

	for tname, tt := range tests {
		t.Run(tname, func(t *testing.T) {
			client := oci.NewClient(tt.store, tt.versionLookup)

			ref, err := name.ParseReference("registry.example.com/my-image:1.2")
			require.NoError(t, err)

			result, err := client.Pull(t.Context(), os.LookupEnv, ref)
			require.ErrorContains(t, err, "POW!!!")
			assert.Empty(t, result)
		})
	}
}
