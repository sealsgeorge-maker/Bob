package build_test

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/layout"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/dist/steps/step/oci/testutil/bldr"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"

	mainBldr "gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"

	"gitlab.com/gitlab-org/step-runner/dist/steps/step/oci/internal/build"
)

func TestStepImageFactory_Create(t *testing.T) {
	t.Run("builds an image specific for an architecture", func(t *testing.T) {
		baseDir := mainBldr.Files(t).
			WriteFileWithPerms("dist/common/func.yml", "spec:", 0o600).
			WriteFile("dist/linux/amd64/program", "123").
			Build()

		common := bldr.OCIArtifact(t).
			Generic().
			WithFrom(filepath.Join(baseDir, "dist/common")).
			WithTo("/my_step").
			BuildArtifacts()

		platformSpecific := bldr.OCIArtifact(t).
			LinuxAMD64().
			WithFrom(filepath.Join(baseDir, "dist/linux/amd64/program")).
			WithTo("/my_step/program").
			BuildArtifacts()

		factory, err := build.NewStepImageFactory(t.TempDir())
		require.NoError(t, err)

		stepImage, err := factory.Create(t.Context(), mainBldr.Version.OneZeroZero, common, platformSpecific)
		require.NoError(t, err)
		require.NotNil(t, stepImage)

		imageDir := writeToDisk(t, stepImage, mainBldr.OCIPlatform.LinuxAMD64)
		require.Equal(t, "spec:", readFile(t, filepath.Join(imageDir, "my_step", "func.yml")))
		require.Equal(t, "123", readFile(t, filepath.Join(imageDir, "my_step", "program")))
	})

	t.Run("returns a persisted oci layout of the image index", func(t *testing.T) {
		baseDir := mainBldr.Files(t).WriteFile("program", "123").Build()

		platformSpecific := bldr.OCIArtifact(t).
			LinuxAMD64().
			WithFrom(filepath.Join(baseDir, "program")).
			WithTo("/my_step/program").
			BuildArtifacts()

		imageIndexDir := t.TempDir()
		factory, err := build.NewStepImageFactory(imageIndexDir)
		require.NoError(t, err)

		stepImage, err := factory.Create(t.Context(), mainBldr.Version.OneZeroZero, build.NewArtifacts(), platformSpecific)
		require.NoError(t, err)

		loadedStepImage, err := layout.ImageIndexFromPath(imageIndexDir)
		require.NoError(t, err)

		beforeManifest, err := stepImage.IndexManifest()
		require.NoError(t, err)

		afterManifest, err := loadedStepImage.IndexManifest()
		require.NoError(t, err)
		require.Equal(t, beforeManifest, afterManifest)

		beforeImageDir := writeToDisk(t, stepImage, mainBldr.OCIPlatform.LinuxAMD64)
		require.Equal(t, "123", readFile(t, filepath.Join(beforeImageDir, "my_step", "program")))

		afterImageDir := writeToDisk(t, loadedStepImage, mainBldr.OCIPlatform.LinuxAMD64)
		require.Equal(t, "123", readFile(t, filepath.Join(afterImageDir, "my_step", "program")))
	})

	t.Run("builds an image with optional platform settings", func(t *testing.T) {
		platform := &v1.Platform{
			Architecture: "amd64",
			OS:           "windows",
			OSVersion:    "10.0.26100.3476",
			OSFeatures:   []string{"win32k"},
			Variant:      "v7",
			Features:     []string{"gpu"},
		}
		platformSpecific := bldr.OCIArtifact(t).WithPlatform(platform).BuildArtifacts()

		factory, err := build.NewStepImageFactory(t.TempDir())
		require.NoError(t, err)

		stepImage, err := factory.Create(t.Context(), mainBldr.Version.OneZeroZero, build.NewArtifacts(), platformSpecific)
		require.NoError(t, err)

		indexManifest, err := stepImage.IndexManifest()
		require.NoError(t, err)
		require.Len(t, indexManifest.Manifests, 1)
		require.Equal(t, "windows", indexManifest.Manifests[0].Platform.OS)
		require.Equal(t, "10.0.26100.3476", indexManifest.Manifests[0].Platform.OSVersion)
		require.Equal(t, []string{"win32k"}, indexManifest.Manifests[0].Platform.OSFeatures)
		require.Equal(t, "amd64", indexManifest.Manifests[0].Platform.Architecture)
		require.Equal(t, "v7", indexManifest.Manifests[0].Platform.Variant)
		require.Equal(t, []string{"gpu"}, indexManifest.Manifests[0].Platform.Features)
	})

	t.Run("normalizes os/architecture names", func(t *testing.T) {
		platform := &v1.Platform{Architecture: "AARCH64", OS: "linux"}
		platformSpecific := bldr.OCIArtifact(t).WithPlatform(platform).BuildArtifacts()

		factory, err := build.NewStepImageFactory(t.TempDir())
		require.NoError(t, err)

		stepImage, err := factory.Create(t.Context(), mainBldr.Version.OneZeroZero, build.NewArtifacts(), platformSpecific)
		require.NoError(t, err)

		indexManifest, err := stepImage.IndexManifest()
		require.NoError(t, err)
		require.Len(t, indexManifest.Manifests, 1)
		require.Equal(t, "linux", indexManifest.Manifests[0].Platform.OS)
		require.Equal(t, "arm64", indexManifest.Manifests[0].Platform.Architecture)
	})

	t.Run("builds images for many architectures", func(t *testing.T) {
		baseDir := mainBldr.Files(t).
			WriteFile("dist/common/func.yml", "spec:").
			WriteFile("dist/linux/amd64/program", "amd64").
			WriteFile("dist/linux/arm64/program", "arm64").
			Build()

		common := bldr.OCIArtifact(t).
			Generic().
			WithFrom(filepath.Join(baseDir, "dist/common")).
			WithTo("/").
			BuildArtifacts()

		platformSpecific := build.NewArtifacts(
			bldr.OCIArtifact(t).
				LinuxAMD64().
				WithFrom(filepath.Join(baseDir, "dist/linux/amd64")).
				WithTo("/").
				Build(),
			bldr.OCIArtifact(t).
				LinuxARM64().
				WithFrom(filepath.Join(baseDir, "dist/linux/arm64")).
				WithTo("/").
				Build())

		factory, err := build.NewStepImageFactory(t.TempDir())
		require.NoError(t, err)

		stepImage, err := factory.Create(t.Context(), mainBldr.Version.OneOneZero, common, platformSpecific)
		require.NoError(t, err)

		t.Run("writes platform files", func(t *testing.T) {
			amd64Dir := writeToDisk(t, stepImage, mainBldr.OCIPlatform.LinuxAMD64)
			require.Equal(t, "spec:", readFile(t, filepath.Join(amd64Dir, "func.yml")))
			require.Equal(t, "amd64", readFile(t, filepath.Join(amd64Dir, "program")))

			arm64Dir := writeToDisk(t, stepImage, mainBldr.OCIPlatform.LinuxARM64)
			require.Equal(t, "spec:", readFile(t, filepath.Join(arm64Dir, "func.yml")))
			require.Equal(t, "arm64", readFile(t, filepath.Join(arm64Dir, "program")))
		})

		t.Run("writes version annotations", func(t *testing.T) {
			indexManifest, err := stepImage.IndexManifest()
			require.NoError(t, err)
			require.Equal(t, "1.1.0", indexManifest.Annotations["org.opencontainers.image.version"])
			require.Len(t, indexManifest.Manifests, 2)

			imageA, err := stepImage.Image(indexManifest.Manifests[0].Digest)
			require.NoError(t, err)

			manifestA, err := imageA.Manifest()
			require.NoError(t, err)
			require.Equal(t, "1.1.0", manifestA.Annotations["org.opencontainers.image.version"])

			imageB, err := stepImage.Image(indexManifest.Manifests[0].Digest)
			require.NoError(t, err)

			manifestB, err := imageB.Manifest()
			require.NoError(t, err)
			require.Equal(t, "1.1.0", manifestB.Annotations["org.opencontainers.image.version"])
		})
	})

	t.Run("writes an empty directory", func(t *testing.T) {
		baseDir := mainBldr.Files(t).WriteDir("/my/files").Build()

		platformSpecific := bldr.OCIArtifact(t).
			LinuxAMD64().
			WithFrom(filepath.Join(baseDir, "my", "files")).
			WithTo("/app/my/files").
			BuildArtifacts()

		factory, err := build.NewStepImageFactory(t.TempDir())
		require.NoError(t, err)

		stepImage, err := factory.Create(t.Context(), mainBldr.Version.OneZeroZero, build.NewArtifacts(), platformSpecific)
		require.NoError(t, err)

		imageDir := writeToDisk(t, stepImage, mainBldr.OCIPlatform.LinuxAMD64)
		myFiles := filepath.Join(imageDir, "app", "my", "files")

		stat, err := os.Stat(myFiles)
		require.NoError(t, err)
		require.True(t, stat.Mode().IsDir())

		entries, err := os.ReadDir(myFiles)
		require.NoError(t, err)
		require.Len(t, entries, 0)
	})

	t.Run("retains file executable permissions", func(t *testing.T) {
		// Windows does not support Unix file permissions (rwxr-xr-x).
		// Windows only distinguishes between read-only (0444) and read-write (0666),
		// and executability is determined by file extension (.exe, .bat) not permission bits.
		// This test validates Unix permission preservation through OCI tar format,
		// which is not applicable on Windows.
		if runtime.GOOS == "windows" {
			t.Skip("Unix permission preservation not applicable on Windows")
		}

		baseDir := mainBldr.Files(t).
			WriteDirWithPerms("dist", 0o755).
			WriteDirWithPerms("dist/common", 0o777).
			WriteFileWithPerms("dist/common/program", "123", 0o755).
			WriteFileWithPerms("dist/common/func.yml", "spec:", 0o600).
			WriteFileWithPerms("program2", "321", 0o755).
			Build()

		artifactDir := bldr.OCIArtifact(t).LinuxAMD64().
			WithFrom(filepath.Join(baseDir, "dist")).
			WithTo("/my_step").
			Build()

		artifactFile := bldr.OCIArtifact(t).LinuxAMD64().
			WithFrom(filepath.Join(baseDir, "program2")).
			WithTo("/my_step/yet-another/program").
			Build()

		platformSpecific := build.NewArtifacts(artifactDir, artifactFile)

		factory, err := build.NewStepImageFactory(t.TempDir())
		require.NoError(t, err)

		stepImage, err := factory.Create(t.Context(), mainBldr.Version.OneZeroZero, build.NewArtifacts(), platformSpecific)
		require.NoError(t, err)
		require.NotNil(t, stepImage)

		imageDir := writeToDisk(t, stepImage, mainBldr.OCIPlatform.LinuxAMD64)

		// directories are always created as 755
		require.Equal(t, "-rwxr-xr-x", readFilePerms(t, filepath.Join(imageDir, "my_step")))
		require.Equal(t, "-rwxr-xr-x", readFilePerms(t, filepath.Join(imageDir, "my_step", "common")))
		require.Equal(t, "-rwxr-xr-x", readFilePerms(t, filepath.Join(imageDir, "my_step", "yet-another")))

		// files are 0o666 and are executable if src file is executable
		require.Equal(t, "-rwxr-xr-x", readFilePerms(t, filepath.Join(imageDir, "my_step", "common", "program")))
		require.Equal(t, "-rw-r--r--", readFilePerms(t, filepath.Join(imageDir, "my_step", "common", "func.yml")))
		require.Equal(t, "-rwxr-xr-x", readFilePerms(t, filepath.Join(imageDir, "my_step", "yet-another", "program")))
	})
}

func writeToDisk(t *testing.T, imageIndex v1.ImageIndex, platform *v1.Platform) string {
	indexManifest, err := imageIndex.IndexManifest()
	require.NoError(t, err)

	manifest := findManifestForPlatform(t, platform, indexManifest.Manifests)

	image, err := imageIndex.Image(manifest.Digest)
	require.NoError(t, err)

	layers, err := image.Layers()
	require.NoError(t, err)

	imageDir := t.TempDir()
	err = oci.NewDiskLayerWriter().Write(t.Context(), layers, imageDir)
	require.NoError(t, err)

	return imageDir
}

func findManifestForPlatform(t *testing.T, platform *v1.Platform, manifests []v1.Descriptor) v1.Descriptor {
	for _, manifest := range manifests {
		if platform.OS == manifest.Platform.OS && platform.Architecture == manifest.Platform.Architecture {
			return manifest
		}
	}

	require.Fail(t, fmt.Sprintf("no manifest found for platform %s/%s", platform.OS, platform.Architecture))
	return v1.Descriptor{}
}

func readFile(t *testing.T, path string) string {
	require.FileExists(t, path)

	data, err := os.ReadFile(path)
	require.NoError(t, err)

	return string(data)
}

func readFilePerms(t *testing.T, path string) string {
	stat, err := os.Stat(path)
	require.NoError(t, err)

	return stat.Mode().Perm().String()
}
