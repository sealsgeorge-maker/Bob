package oci_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"
)

func TestDiskLayerWriter(t *testing.T) {
	t.Run("writes files and directories to disk", func(t *testing.T) {
		layer := bldr.OCIImageLayer(t).WithFile("/path/to/file", []byte("foobar")).Build()
		dir := t.TempDir()

		err := oci.NewDiskLayerWriter().Write(t.Context(), []v1.Layer{layer}, dir)
		require.NoError(t, err)

		fileContent, err := os.ReadFile(filepath.Join(dir, "path/to/file"))
		require.NoError(t, err)
		require.Equal(t, []byte("foobar"), fileContent)
	})

	t.Run("files keep permissions they were packaged as", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("Unix permission bits not applicable on Windows")
		}

		layer := bldr.OCIImageLayer(t).WithFileWithPerms("/my-file", []byte{}, 0o755).Build()
		dir := t.TempDir()

		err := oci.NewDiskLayerWriter().Write(t.Context(), []v1.Layer{layer}, dir)
		require.NoError(t, err)

		info, err := os.Stat(filepath.Join(dir, "/my-file"))
		require.NoError(t, err)
		require.Equal(t, "-rwxr-xr-x", info.Mode().String())
	})

	t.Run("writes empty files to disk", func(t *testing.T) {
		layer := bldr.OCIImageLayer(t).WithFile("/my-file", []byte{}).Build()
		dir := t.TempDir()

		err := oci.NewDiskLayerWriter().Write(t.Context(), []v1.Layer{layer}, dir)
		require.NoError(t, err)

		fileContent, err := os.ReadFile(filepath.Join(dir, "/my-file"))
		require.NoError(t, err)
		require.Equal(t, []byte{}, fileContent)
	})
}
