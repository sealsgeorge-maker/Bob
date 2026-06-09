package integration_test

import (
	"fmt"
	"os"
	"runtime"
	"testing"

	"gitlab.com/gitlab-org/step-runner/cmd/run"
	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
	"gitlab.com/gitlab-org/step-runner/proto"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
)

const (
	stepResultsFileJSON = "step-results.json"
)

func TestRunCmd(t *testing.T) {
	t.Skip("skip temporarily while we migrate OCI to function steps")
	t.Run("runs step loaded from OCI image", func(t *testing.T) {
		echoStepDir := bldr.Project(t).Resource("integration_test/steps/echo")
		_ = os.Remove(stepResultsFileJSON)

		registry := bldr.StartOCIRegistryServer(t)
		remoteImgRef := registry.RefToImage("my-image", "1.0.0")

		echoStepContents := []byte(`spec:
  inputs:
    echo:
      type: string
  outputs:
    echo:
      type: string
---
exec:
  command: [ "${{ func_dir }}/run", "${{ output_file }}", "echo", "${{inputs.echo}}" ]
`)

		runPath := fmt.Sprintf("%s/run", echoStepDir)
		runInImage := "/run"
		if runtime.GOOS == "windows" {
			runPath += ".exe"
			runInImage += ".exe"
		}
		writeOutputBinary, err := os.ReadFile(runPath)
		require.NoError(t, err)

		layer := bldr.OCIImageLayer(t).
			WithFile("/func.yml", echoStepContents).
			WithFileWithPerms(runInImage, writeOutputBinary, 0755).
			Build()

		img := bldr.OCIImage(t).
			WithLayer(layer).
			Build()
		imgIndex := bldr.OCIImageIndex(t).WithImageForThisPlatform(img).Build()
		registry.PushImageIndex(remoteImgRef, imgIndex)

		cmd := run.NewCmd()
		cmd.SetArgs([]string{
			"--write-steps-results",
			"--oci-registry", registry.Address(),
			"--oci-repository", remoteImgRef.Context().RepositoryStr(),
			"--oci-tag", remoteImgRef.Identifier(),
			"--inputs",
			"echo=hello world",
			"--step-results-file",
			stepResultsFileJSON,
		})
		err = cmd.Execute()
		require.NoError(t, err)

		file, err := os.ReadFile(stepResultsFileJSON)
		require.NoError(t, err)

		var result proto.StepResult
		err = protojson.Unmarshal(file, &result)
		require.NoError(t, err)
		require.Equal(t, proto.StepResult_success, result.Status)
		require.Len(t, result.SubStepResults, 1)
		require.Equal(t, "hello world", result.SubStepResults[0].Outputs["echo"].GetStringValue(), string(file))
	})

	t.Run("runs step loaded from OCI image in subdirectory with different filename", func(t *testing.T) {
		copyFileStepDir := bldr.Project(t).Resource("integration_test/steps/copy_file")
		_ = os.Remove(stepResultsFileJSON)

		registry := bldr.StartOCIRegistryServer(t)
		remoteImgRef := registry.RefToImage("my-image", "1.0.0")

		stepYAML := `
spec:
  outputs:
    echo:
      type: string
---
exec:
  command: [ "${{ func_dir }}/run", "${{ func_dir }}/foo.json", "${{ output_file }}" ]`

		fooJSON := fmt.Sprintf("%s\n", `{"name": "echo", "value": "hello world!"}`)

		copyFilePath := fmt.Sprintf("%s/run", copyFileStepDir)
		copyFileInImage := "/foo/bar/run"
		if runtime.GOOS == "windows" {
			copyFilePath += ".exe"
			copyFileInImage += ".exe"
		}
		copyFileBinary, err := os.ReadFile(copyFilePath)
		require.NoError(t, err)

		layer := bldr.OCIImageLayer(t).
			WithFile("/foo/bar/foo-func.yml", []byte(stepYAML)).
			WithFile("/foo/bar/foo.json", []byte(fooJSON)).
			WithFileWithPerms(copyFileInImage, copyFileBinary, 0755).
			Build()

		img := bldr.OCIImage(t).
			WithLayer(layer).
			Build()
		imgIndex := bldr.OCIImageIndex(t).WithImageForThisPlatform(img).Build()
		registry.PushImageIndex(remoteImgRef, imgIndex)

		cmd := run.NewCmd()
		cmd.SetArgs([]string{
			"--write-steps-results",
			"--oci-registry", registry.Address(),
			"--oci-repository", remoteImgRef.Context().RepositoryStr(),
			"--oci-tag", remoteImgRef.Identifier(),
			"--oci-dir", "/foo/bar",
			"--oci-filename", "foo-func.yml",
			"--step-results-file",
			stepResultsFileJSON,
		})
		err = cmd.Execute()
		require.NoError(t, err)

		file, err := os.ReadFile(stepResultsFileJSON)
		require.NoError(t, err)

		var result proto.StepResult
		err = protojson.Unmarshal(file, &result)
		require.NoError(t, err)
		require.Equal(t, proto.StepResult_success, result.Status)
		require.Len(t, result.SubStepResults, 1)
		require.Equal(t, "hello world!", result.SubStepResults[0].Outputs["echo"].GetStringValue(), string(file))
	})
}
