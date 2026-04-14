package oci_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"
)

func TestOutputs_Write(t *testing.T) {
	t.Run("writes outputs to file", func(t *testing.T) {
		imgRef := name.MustParseReference("registry.gitlab.com:8080/my-group/my-project/image:10.1.1")
		outputFile := filepath.Join(t.TempDir(), "output.txt")

		downloadDir := filepath.Join("/", "path", "to", "step_dir")
		err := oci.NewOutputs(outputFile).Write(downloadDir, imgRef, "func.yml")
		require.NoError(t, err)

		fileData, err := os.ReadFile(outputFile)
		require.NoError(t, err)

		lines := strings.Split(string(fileData), "\n")
		expectedPath := filepath.Join(downloadDir, "func.yml")
		expectedPathJSON, _ := json.Marshal(map[string]string{"name": "fetched_step_path", "value": expectedPath})
		require.JSONEq(t, string(expectedPathJSON), lines[0])
		require.Equal(t, `{"name":"ref","value":"registry.gitlab.com:8080/my-group/my-project/image:10.1.1"}`, lines[1])
	})
}
