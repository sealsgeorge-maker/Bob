package remote_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	remoteRepo "github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"

	"gitlab.com/gitlab-org/step-runner/dist/steps/step/oci/internal/promote/remote"
)

func TestPush(t *testing.T) {
	t.Run("pushes image index to repository", func(t *testing.T) {
		registry := bldr.StartOCIRegistryServer(t)
		imgRef := registry.RefToImage("app", "3.0.0")
		fromImg := bldr.OCIImageIndex(t).WithVersion("3.0.0").Build()

		err := remote.Push(t.Context(), fromImg, os.LookupEnv, imgRef)
		require.NoError(t, err)

		toImg, err := remoteRepo.Index(imgRef)
		require.NoError(t, err)

		fromDigest, err := fromImg.Digest()
		require.NoError(t, err)

		toDigest, err := toImg.Digest()
		require.NoError(t, err)
		require.Equal(t, fromDigest, toDigest)
	})

	t.Run("pushes images to repository", func(t *testing.T) {
		registry := bldr.StartOCIRegistryServer(t)
		imgRef := registry.RefToImage("app", "1.2.3")

		platImgA := bldr.OCIImage(t).WithFile("func.yml", []byte("spec: amd64")).Build()
		platImgB := bldr.OCIImage(t).WithFile("func.yml", []byte("spec: arm64")).Build()
		fromImg := bldr.OCIImageIndex(t).
			WithPlatformImage(bldr.OCIPlatform.LinuxAMD64, platImgA).
			WithPlatformImage(bldr.OCIPlatform.LinuxARM64, platImgB).
			WithVersion("1.2.3").
			Build()

		err := remote.Push(t.Context(), fromImg, os.LookupEnv, imgRef)
		require.NoError(t, err)

		toImg, err := remoteRepo.Index(imgRef)
		require.NoError(t, err)

		fromDigest, err := fromImg.Digest()
		require.NoError(t, err)

		toDigest, err := toImg.Digest()
		require.NoError(t, err)
		require.Equal(t, fromDigest, toDigest)

		imageDir := fetchImage(t, imgRef, bldr.OCIPlatform.LinuxARM64)
		stepYml, err := os.ReadFile(filepath.Join(imageDir, "func.yml"))
		require.NoError(t, err)
		require.Equal(t, []byte("spec: arm64"), stepYml)
	})
}

func fetchImage(t *testing.T, imgRef name.Reference, forPlatforms ...*v1.Platform) string {
	remoteStore := oci.NewRemoteImageStore(
		filepath.Join(t.TempDir(), "remote-store"),
		oci.WithPlatforms(forPlatforms...))
	imageDir, err := oci.NewClient(remoteStore, remoteStore).Pull(t.Context(), os.LookupEnv, imgRef)
	require.NoError(t, err)

	return imageDir
}
