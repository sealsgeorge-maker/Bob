package runner_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"
	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
)

func TestOCIStepResource(t *testing.T) {
	remoteStore := oci.NewRemoteImageStore(filepath.Join(t.TempDir(), "step-runner-image-store"))
	cachedStore := oci.NewCachedImageStore(remoteStore, filepath.Join(t.TempDir(), "step-runner-caches-store"))
	ociClient := oci.NewClient(cachedStore, remoteStore)

	t.Run("loads OCI step", func(t *testing.T) {
		registry := bldr.StartOCIRegistryServer(t)
		img := bldr.OCIImage(t).WithFile("/func.yml", []byte("spec:\n---\nexec: {command: [bash]}")).Build()
		imgRef, _ := registry.PushPlatformImage("my-image:1.0.0", img)

		view := bldr.InterpolationCtx().
			WithEnvVar("REGISTRY", imgRef.Context().RegistryStr()).
			WithEnvVar("REPOSITORY", imgRef.Context().RepositoryStr()).
			WithEnvVar("TAG", imgRef.Identifier()).
			WithEnvVar("STEP_DIR", "").
			Build()

		resource := runner.NewOCIStepResource(ociClient, "${{env.REGISTRY}}", "${{env.REPOSITORY}}", "${{env.TAG}}", "${{env.STEP_DIR}}", "func.yml")
		funcDesc, err := resource.Fetch(t.Context(), view)
		require.NoError(t, err)

		stepYml, err := os.ReadFile(filepath.Join(funcDesc.Dir(), "func.yml"))
		require.NoError(t, err)
		assert.Equal(t, string(stepYml), "spec:\n---\nexec: {command: [bash]}")
	})

	t.Run("loads OCI step using a digest", func(t *testing.T) {
		registry := bldr.StartOCIRegistryServer(t)
		img := bldr.OCIImage(t).WithFile("/func.yml", []byte("spec:\n---\nexec: {command: [sh]}")).Build()
		_, imgIndex := registry.PushPlatformImage("image:1.0.0", img)

		digest, err := imgIndex.Digest()
		require.NoError(t, err)
		digestRef := registry.RefToImageDigest("image", digest)

		resource := runner.NewOCIStepResource(ociClient, digestRef.Context().RegistryStr(), digestRef.Context().RepositoryStr(), digestRef.Identifier(), "", "func.yml")
		funcDesc, err := resource.Fetch(context.Background(), bldr.InterpolationCtx().Build())
		require.NoError(t, err)

		stepYml, err := os.ReadFile(filepath.Join(funcDesc.Dir(), "func.yml"))
		require.NoError(t, err)
		assert.Equal(t, string(stepYml), "spec:\n---\nexec: {command: [sh]}")
	})

	t.Run("loads OCI step in sub-directory", func(t *testing.T) {
		registry := bldr.StartOCIRegistryServer(t)
		img := bldr.OCIImage(t).WithFile("/foo/bar/bob/func.yml", []byte("spec:\n---\nexec: {command: [bash]}")).Build()
		imgRef, _ := registry.PushPlatformImage("my-image:1.0.0", img)

		stepDir := "foo/bar/bob"
		resource := runner.NewOCIStepResource(ociClient, imgRef.Context().RegistryStr(), imgRef.Context().RepositoryStr(), imgRef.Identifier(), stepDir, "func.yml")
		funcDesc, err := resource.Fetch(context.Background(), bldr.InterpolationCtx().Build())
		require.NoError(t, err)

		stepYml, err := os.ReadFile(filepath.Join(funcDesc.Dir(), "func.yml"))
		require.NoError(t, err)
		assert.Equal(t, string(stepYml), "spec:\n---\nexec: {command: [bash]}")
	})

	t.Run("retains file permissions", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("Unix permission bits not applicable on Windows")
		}

		registry := bldr.StartOCIRegistryServer(t)
		layer := bldr.OCIImageLayer(t).
			WithFileWithPerms("/my-step/subfolder/program", []byte("123"), 0o755).
			WithFileWithPerms("/my-step/func.yml", []byte("spec:\n---\nexec: {command: [bash]}"), 0o640).
			Build()
		img := bldr.OCIImage(t).WithLayer(layer).Build()
		imgRef, _ := registry.PushPlatformImage("my-image:1.0.0", img)

		interpolationCtx := bldr.InterpolationCtx().Build()
		resource := runner.NewOCIStepResource(ociClient, imgRef.Context().RegistryStr(), imgRef.Context().RepositoryStr(), imgRef.Identifier(), "my-step", "func.yml")
		funcDesc, err := resource.Fetch(context.Background(), interpolationCtx)
		require.NoError(t, err)

		// directories are always created as 755
		assert.Equal(t, "-rwxr-xr-x", readFilePerms(t, filepath.Join(funcDesc.Dir())))
		assert.Equal(t, "-rwxr-xr-x", readFilePerms(t, filepath.Join(funcDesc.Dir(), "subfolder")))

		// files retain their permissions
		assert.Equal(t, "-rwxr-xr-x", readFilePerms(t, filepath.Join(funcDesc.Dir(), "subfolder", "program")))
		assert.Equal(t, "-rw-r-----", readFilePerms(t, filepath.Join(funcDesc.Dir(), "func.yml")))
	})
}

func readFilePerms(t *testing.T, path string) string {
	stat, err := os.Stat(path)
	require.NoError(t, err)

	return stat.Mode().Perm().String()
}
