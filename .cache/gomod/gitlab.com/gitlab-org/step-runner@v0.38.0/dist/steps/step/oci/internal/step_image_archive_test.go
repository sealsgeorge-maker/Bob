package internal_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"

	"gitlab.com/gitlab-org/step-runner/dist/steps/step/oci/internal"
)

func TestStepImageArchive(t *testing.T) {
	t.Run("packs and unpacks index image", func(t *testing.T) {
		imgA := bldr.OCIImage(t).WithFile("/my-steps/func.yml", []byte("Hello, amd64")).Build()
		imgB := bldr.OCIImage(t).WithFile("/my-steps/func.yml", []byte("Hello, arm64")).Build()
		imgIndex, imgIndexDir := bldr.OCIImageIndex(t).
			WithPlatformImage(bldr.OCIPlatform.LinuxAMD64, imgA).
			WithPlatformImage(bldr.OCIPlatform.LinuxARM64, imgB).
			WithVersion(bldr.Version.OneZeroZero.String()).
			BuildOCILayout()

		archive := internal.NewStepImageArchive(filepath.Join(t.TempDir(), internal.ArchiveName))

		tarFile, _, err := archive.Pack(t.Context(), imgIndexDir)
		require.NoError(t, err)
		require.NotEmpty(t, tarFile)
		require.Contains(t, tarFile, internal.ArchiveName)

		outputDir := t.TempDir()
		extractedImgIndex, version, err := archive.Unpack(t.Context(), outputDir)
		require.NoError(t, err)
		require.Equal(t, "1.0.0", version.String())

		beforeDigest, err := imgIndex.Digest()
		require.NoError(t, err)
		afterDigest, err := extractedImgIndex.Digest()
		require.NoError(t, err)
		require.Equal(t, beforeDigest, afterDigest)
	})

	t.Run("fails when version annotation is missing", func(t *testing.T) {
		img := bldr.OCIImage(t).Build()
		_, imgIndexDir := bldr.OCIImageIndex(t).
			WithPlatformImage(bldr.OCIPlatform.LinuxARM64, img).
			WithVersion("").
			BuildOCILayout()

		archive := internal.NewStepImageArchive(filepath.Join(t.TempDir(), internal.ArchiveName))

		tarFile, _, err := archive.Pack(t.Context(), imgIndexDir)
		require.NoError(t, err)
		require.NotEmpty(t, tarFile)
		require.Contains(t, tarFile, internal.ArchiveName)

		outputDir := t.TempDir()
		_, _, err = archive.Unpack(t.Context(), outputDir)
		require.Error(t, err)
		require.Contains(t, err.Error(), "version not found in image index annotation org.opencontainers.image.version")
	})
}
