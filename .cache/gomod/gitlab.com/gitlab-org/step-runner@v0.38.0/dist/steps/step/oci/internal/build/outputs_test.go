package build_test

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"

	"gitlab.com/gitlab-org/step-runner/dist/steps/step/oci/internal/build"
)

func TestOutputs_Write(t *testing.T) {
	t.Run("writes ref to file", func(t *testing.T) {
		outputFile := filepath.Join(t.TempDir(), "output.txt")

		archive := path.Join(t.TempDir(), "archive.tar")
		err := os.WriteFile(archive, []byte("1234567890"), 0o600)
		require.NoError(t, err)

		archiveStat, err := os.Stat(archive)
		require.NoError(t, err)

		err = build.NewOutputs(outputFile).Write(bldr.OCIImageIndex(t).Build(), bldr.Version.OneOneZero, archive, archiveStat)
		require.NoError(t, err)

		fileData, err := os.ReadFile(outputFile)
		require.NoError(t, err)

		lines := strings.Split(string(fileData), "\n")
		require.Regexp(t, `{"name":"digest","value":{"algorithm":"sha256","hash":"[a-f0-9]{64}","value":"sha256:[a-f0-9]{64}"}}`, lines[0])
		require.Equal(t, `{"name":"archive","value":{"name":"archive.tar","size":10}}`, lines[1])
		require.Equal(t, `{"name":"version","value":"1.1.0"}`, lines[2])
	})
}
