package script_test

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/dist/steps/script"
	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
)

func TestRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("script steps are not supported on Windows")
	}
	parentExportFile := filepath.Join(t.TempDir(), "parent_export_file")

	stdout := &bytes.Buffer{}
	globalCtx := bldr.GlobalContext(t).WithStdOutputs(stdout, stdout).Build()

	stepsCtx := bldr.StepsContext(t).
		WithInput("script", structpb.NewStringValue("echo 'Hello World'")).
		WithInput("parent_export_file", structpb.NewStringValue(parentExportFile)).
		WithEnv("PATH", os.Getenv("PATH")).
		WithGlobalContext(globalCtx).
		Build()

	err := script.Run(t.Context(), stepsCtx)
	require.NoError(t, err)
	require.Contains(t, stdout.String(), "Hello World")
}
