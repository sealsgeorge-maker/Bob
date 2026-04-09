//go:build !windows

package build_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"

	"gitlab.com/gitlab-org/step-runner/dist/steps/step/oci/internal/build"
)

func TestCreateLayer_NamedPipe(t *testing.T) {
	t.Run("named pipe", func(t *testing.T) {
		baseDir := filepath.Join(os.TempDir(), bldr.Random(t).String())
		namedPipePath := filepath.Join(baseDir, "named.pipe")
		require.NoError(t, os.MkdirAll(baseDir, 0o755))
		t.Cleanup(func() { _ = os.RemoveAll(baseDir) })

		err := syscall.Mkfifo(namedPipePath, 0o666)
		require.NoError(t, err)

		factory, err := build.NewOCIImageFactory(t.TempDir())
		require.NoError(t, err)

		_, err = factory.CreateLayer(t.Context(), provide(os.DirFS(baseDir)))
		require.Error(t, err)
		require.Contains(t, err.Error(), "tar: cannot add non-regular file")
	})
}
