package oci_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"

	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
)

func newCachedImageStore(t *testing.T, remote oci.ImageStore) (string, *oci.CachedImageStore) {
	cacheDir := filepath.Join(t.TempDir(), "cached-store")
	return cacheDir, oci.NewCachedImageStore(remote, cacheDir)
}

func TestCachedImageStore_Fetch(t *testing.T) {
	t.Run("semantic version tag - cache miss", func(t *testing.T) {
		mockRemote := oci.NewMockImageStore(t)
		cacheDir, store := newCachedImageStore(t, mockRemote)

		ref, err := name.ParseReference("registry.example.com/my-image:1.2.3")
		require.NoError(t, err)

		mockImage := bldr.OCIImage(t).WithFile("/func.yml", []byte("test step")).WithVersion("1.2.3").Build()
		remotePath := filepath.Join(t.TempDir(), "remote-store", oci.PathReplacer.Replace(ref.Name()))

		mockRemote.On("Fetch", t.Context(), mock.Anything, ref).Run(func(_ mock.Arguments) {
			require.NoError(t, oci.WriteImage(t.Context(), remotePath, ref.Name(), mockImage))
		}).Return(remotePath, nil).Once()

		stepPath, err := store.Fetch(t.Context(), os.LookupEnv, ref)
		require.NoError(t, err)

		expectedPath := filepath.Join(cacheDir, "registry.example.com", "my-image", "1.2.3")
		assert.Equal(t, expectedPath, stepPath)
		assert.DirExists(t, stepPath)

		stepFile := filepath.Join(stepPath, "func.yml")
		assert.FileExists(t, stepFile)
		content, err := os.ReadFile(stepFile)
		require.NoError(t, err)
		assert.Equal(t, "test step", string(content))
	})

	t.Run("semantic version tag - cache hit", func(t *testing.T) {
		cacheDir, store := newCachedImageStore(t, nil)

		ref, err := name.ParseReference("registry.example.com/my-image:2.1.0")
		require.NoError(t, err)

		expectedPath := filepath.Join(cacheDir, "registry.example.com", "my-image", "2.1.0")
		require.NoError(t, os.MkdirAll(expectedPath, 0o700))

		stepPath, err := store.Fetch(t.Context(), os.LookupEnv, ref)
		require.NoError(t, err)

		assert.Equal(t, expectedPath, stepPath)
	})

	t.Run("semantic version with release candidate - cache miss", func(t *testing.T) {
		mockRemote := oci.NewMockImageStore(t)
		cacheDir, store := newCachedImageStore(t, mockRemote)

		ref, err := name.ParseReference("registry.example.com/my-image:1.2.3-rc1")
		require.NoError(t, err)

		mockImage := bldr.OCIImage(t).WithVersion("1.2.3-rc1").Build()
		remotePath := filepath.Join(t.TempDir(), "remote-store", oci.PathReplacer.Replace(ref.Name()))

		mockRemote.On("Fetch", t.Context(), mock.Anything, ref).Run(func(_ mock.Arguments) {
			require.NoError(t, oci.WriteImage(t.Context(), remotePath, ref.Name(), mockImage))
		}).Return(remotePath, nil).Once()

		stepPath, err := store.Fetch(t.Context(), os.LookupEnv, ref)
		require.NoError(t, err)

		expectedPath := filepath.Join(cacheDir, "registry.example.com", "my-image", "1.2.3-rc1")
		assert.Equal(t, expectedPath, stepPath)
		assert.DirExists(t, stepPath)
	})

	t.Run("error fetching image from remote", func(t *testing.T) {
		mockRemote := oci.NewMockImageStore(t)
		_, store := newCachedImageStore(t, mockRemote)

		ref, err := name.ParseReference("registry.example.com/my-image:1.0.0")
		require.NoError(t, err)

		mockRemote.On("Fetch", t.Context(), mock.Anything, ref).Return("", errors.New("fetch error")).Once()

		stepPath, err := store.Fetch(t.Context(), os.LookupEnv, ref)
		require.Error(t, err)

		assert.Contains(t, err.Error(), "fetch error")
		assert.Empty(t, stepPath)
	})

	t.Run("path sanitization for special characters", func(t *testing.T) {
		mockRemote := oci.NewMockImageStore(t)
		cacheDir, store := newCachedImageStore(t, mockRemote)

		ref, err := name.ParseReference("registry.example.com:5000/my-namespace/my-image:1.0.0")
		require.NoError(t, err)

		remotePath := filepath.Join(t.TempDir(), "remote-store", oci.PathReplacer.Replace(ref.Name()))

		mockRemote.On("Fetch", t.Context(), mock.Anything, ref).Run(func(_ mock.Arguments) {
			require.NoError(t, oci.WriteImage(t.Context(), remotePath, ref.Name(), bldr.OCIImage(t).Build()))
		}).Return(remotePath, nil).Once()

		stepPath, err := store.Fetch(t.Context(), os.LookupEnv, ref)
		require.NoError(t, err)
		expectedPath := filepath.Join(cacheDir, "registry.example.com", "5000", "my-namespace", "my-image", "1.0.0")

		assert.Equal(t, expectedPath, stepPath)
		assert.DirExists(t, stepPath)
	})
}
