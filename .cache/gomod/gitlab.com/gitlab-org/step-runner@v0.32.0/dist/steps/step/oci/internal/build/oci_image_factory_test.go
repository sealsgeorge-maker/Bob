package build_test

import (
	"archive/tar"
	"context"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"

	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"

	"gitlab.com/gitlab-org/step-runner/dist/steps/step/oci/internal/build"
)

func TestOCIImageFactory_BuildLayer(t *testing.T) {
	t.Run("creates empty layer", func(t *testing.T) {
		archiveFS := bldr.Files(t).BuildFS()

		factory, err := build.NewOCIImageFactory(t.TempDir())
		require.NoError(t, err)

		layer, err := factory.CreateLayer(t.Context(), provide(archiveFS))
		require.NoError(t, err)

		uncompressed, err := layer.Uncompressed()
		require.NoError(t, err)
		defer func() { _ = uncompressed.Close() }()

		untar := tar.NewReader(uncompressed)
		_, err = untar.Next()
		require.Equal(t, io.EOF, err)
	})

	t.Run("has steps media type", func(t *testing.T) {
		factory, err := build.NewOCIImageFactory(t.TempDir())
		require.NoError(t, err)

		layer, err := factory.CreateLayer(t.Context(), provide(bldr.Files(t).BuildFS()))
		require.NoError(t, err)

		mediaType, err := layer.MediaType()
		require.NoError(t, err)
		require.Equal(t, "application/vnd.gitlab.step.layer.v1.tar+zstd", string(mediaType))
	})

	t.Run("archives using tar format", func(t *testing.T) {
		archiveFS := bldr.Files(t).
			WriteFile("/animals/sheep.txt", "how now brown cow").
			BuildFS()

		factory, err := build.NewOCIImageFactory(t.TempDir())
		require.NoError(t, err)

		layer, err := factory.CreateLayer(t.Context(), provide(archiveFS))
		require.NoError(t, err)

		mediaType, err := layer.MediaType()
		require.NoError(t, err)
		require.Equal(t, "application/vnd.gitlab.step.layer.v1.tar+zstd", string(mediaType))

		uncompressed, err := layer.Uncompressed()
		require.NoError(t, err)
		defer func() { _ = uncompressed.Close() }()

		untar := tar.NewReader(uncompressed)
		next, err := untar.Next()
		require.NoError(t, err)
		require.Equal(t, "animals/", next.Name)

		next, err = untar.Next()
		require.NoError(t, err)
		require.Equal(t, "animals/sheep.txt", next.Name)

		data, err := io.ReadAll(untar)
		require.NoError(t, err)
		require.Equal(t, "how now brown cow", string(data))
	})

	t.Run("only tars files and directories", func(t *testing.T) {
		t.Run("sockets", func(t *testing.T) {
			baseDir := filepath.Join(os.TempDir(), bldr.Random(t).String())
			socketPath := filepath.Join(baseDir, "example.sock")
			require.NoError(t, os.MkdirAll(baseDir, 0o755))
			t.Cleanup(func() { _ = os.RemoveAll(baseDir) })

			listener, err := net.Listen("unix", socketPath)
			require.NoError(t, err)
			t.Cleanup(func() { _ = listener.Close() })

			factory, err := build.NewOCIImageFactory(t.TempDir())
			require.NoError(t, err)

			_, err = factory.CreateLayer(t.Context(), provide(os.DirFS(baseDir)))
			require.Error(t, err)
			require.Contains(t, err.Error(), "tar: cannot add non-regular file")
		})

		t.Run("symlinks", func(t *testing.T) {
			if runtime.GOOS == "windows" {
				t.Skip("skipping test on Windows because symlinks may require elevated permissions")
			}

			archiveFS := bldr.Files(t).
				WriteFile("sheep.txt", "baa").
				WriteSymlink("white-fluffy.txt", "sheep.txt").
				BuildFS()

			factory, err := build.NewOCIImageFactory(t.TempDir())
			require.NoError(t, err)

			_, err = factory.CreateLayer(t.Context(), provide(archiveFS))
			require.Error(t, err)
			require.Contains(t, err.Error(), "tar: cannot add non-regular file")
		})
	})

	t.Run("compresses using zstd", func(t *testing.T) {
		archiveFS := bldr.Files(t).WriteFile("/sheep.txt", "baa").BuildFS()

		factory, err := build.NewOCIImageFactory(t.TempDir())
		require.NoError(t, err)

		layer, err := factory.CreateLayer(t.Context(), provide(archiveFS))
		require.NoError(t, err)

		compressed, err := layer.Compressed()
		require.NoError(t, err)
		defer func() { _ = compressed.Close() }()

		data, err := io.ReadAll(compressed)
		require.NoError(t, err)
		require.Equal(t, []byte{0x28, 0xB5, 0x2F, 0xFD}, data[:4]) // zstd start byte sequence
	})

	t.Run("can rebuild the same folder", func(t *testing.T) {
		archiveFS := bldr.Files(t).WriteFile("/sheep.txt", "baa").BuildFS()

		factory, err := build.NewOCIImageFactory(t.TempDir())
		require.NoError(t, err)

		layerA, err := factory.CreateLayer(t.Context(), provide(archiveFS))
		require.NoError(t, err)
		require.NotNil(t, layerA)

		layerB, err := factory.CreateLayer(t.Context(), provide(archiveFS))
		require.NoError(t, err)
		require.NotNil(t, layerB)

		digestA, err := layerA.Digest()
		require.NoError(t, err)

		digestB, err := layerB.Digest()
		require.NoError(t, err)
		require.Equal(t, digestA, digestB)
	})

	t.Run("archives empty directories", func(t *testing.T) {
		archiveFS := bldr.Files(t).WriteDir("/animals/mammals").BuildFS()

		factory, err := build.NewOCIImageFactory(t.TempDir())
		require.NoError(t, err)

		layer, err := factory.CreateLayer(t.Context(), provide(archiveFS))
		require.NoError(t, err)

		uncompressed, err := layer.Uncompressed()
		require.NoError(t, err)
		defer func() { _ = uncompressed.Close() }()

		untar := tar.NewReader(uncompressed)
		next, err := untar.Next()
		require.NoError(t, err)
		require.Equal(t, "animals/", next.Name)
		require.Equal(t, tar.TypeDir, int32(next.Typeflag))

		next, err = untar.Next()
		require.NoError(t, err)
		require.Equal(t, "animals/mammals/", next.Name)
		require.Equal(t, tar.TypeDir, int32(next.Typeflag))
	})
}

func TestImageFactory_CreateImage(t *testing.T) {
	createdAt, err := time.Parse(time.RFC3339, "2024-02-18T15:04:05Z")
	require.NoError(t, err)

	layerA := bldr.Files(t).WriteFile("/foo", []byte("foo")).BuildFS()
	layerB := bldr.Files(t).WriteFile("/bar", []byte("bar")).BuildFS()

	version, err := oci.ParseSemanticVersion("1.2.3")
	require.NoError(t, err)

	factory, err := build.NewOCIImageFactory(t.TempDir())
	require.NoError(t, err)

	image, err := factory.CreateImage(t.Context(), createdAt, version, provide(layerA), provide(layerB))
	require.NoError(t, err)

	layers, err := image.Layers()
	require.NoError(t, err)
	require.Len(t, layers, 2)

	manifest, err := image.Manifest()
	require.NoError(t, err)
	require.Equal(t, "application/vnd.oci.image.manifest.v1+json", string(manifest.MediaType))
	require.Equal(t, "2024-02-18T15:04:05Z", manifest.Annotations["org.opencontainers.image.created"])
	require.Equal(t, "1.2.3", manifest.Annotations["org.opencontainers.image.version"])
}

func TestImageFactory_CreateImageIndex(t *testing.T) {
	createdAt, err := time.Parse(time.RFC3339, "2024-02-18T15:04:05Z")
	require.NoError(t, err)

	image := bldr.OCIImage(t).Build()
	imagePlatform := build.PlatformImage{Image: image, Platform: bldr.OCIPlatform.LinuxARM64v7}

	version, err := oci.ParseSemanticVersion("1.2.3")
	require.NoError(t, err)

	factory, err := build.NewOCIImageFactory(t.TempDir())
	require.NoError(t, err)

	imageIndex, err := factory.CreateImageIndex(createdAt, version, imagePlatform)
	require.NoError(t, err)

	mediaType, err := imageIndex.MediaType()
	require.NoError(t, err)
	require.Equal(t, "application/vnd.oci.image.index.v1+json", string(mediaType))

	manifest, err := imageIndex.IndexManifest()
	require.NoError(t, err)
	require.Len(t, manifest.Manifests, 1)

	firstManifest := manifest.Manifests[0]
	require.Equal(t, "application/vnd.oci.image.manifest.v1+json", string(firstManifest.MediaType))
	require.Equal(t, "linux", firstManifest.Platform.OS)
	require.Equal(t, "arm64", firstManifest.Platform.Architecture)
	require.Equal(t, "v7", firstManifest.Platform.Variant)
	require.Equal(t, "2024-02-18T15:04:05Z", manifest.Annotations["org.opencontainers.image.created"])
	require.Equal(t, "1.2.3", manifest.Annotations["org.opencontainers.image.version"])

	loadedImg, err := imageIndex.Image(firstManifest.Digest)
	require.NoError(t, err)
	require.NotNil(t, loadedImg)
}

type ProvideFS struct {
	files fs.FS
}

func provide(files fs.FS) ProvideFS {
	return ProvideFS{files}
}

func (p ProvideFS) FS(_ context.Context) (fs.FS, func(), error) {
	return p.files, func() {}, nil
}

func (p ProvideFS) LogAttrs() []any {
	return []any{}
}
