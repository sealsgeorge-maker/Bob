//go:build integration

package plugin

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/buildlogger"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	"gitlab.com/gitlab-org/gitlab-runner/executors"
)

func buildStubPlugin(t *testing.T) string {
	t.Helper()

	tempDir := t.TempDir()
	binaryPath := filepath.Join(tempDir, "stub-plugin")

	cmd := exec.Command("go", "build", "-o", binaryPath, "./stub/main.go")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	err := cmd.Run()
	require.NoError(t, err, "Failed to compile stub plugin")

	return binaryPath
}

func TestPluginExecutor_Integration(t *testing.T) {
	stubPath := buildStubPlugin(t)

	var traceBuffer bytes.Buffer
	_ = traceBuffer // wired via buildlogger below
	build := &common.Build{
		Job: spec.Job{
			Variables: spec.Variables{{Key: "CI_PROJECT_ID", Value: "123"}},
		},
		Runner: &common.RunnerConfig{
			RunnerSettings: common.RunnerSettings{
				Custom: &common.CustomConfig{
					ConfigExec: stubPath,
				},
			},
		},
	}

	var traceBuffer bytes.Buffer

	buildTrace := &common.MockJobTrace{}
	buildTrace.On("Write", mock.Anything).Run(func(args mock.Arguments) {
		_, _ = traceBuffer.Write(args.Get(0).([]byte))
	}).Return(0, nil)
	buildTrace.On("IsStdout").Return(false).Maybe()
	buildTrace.On("Success").Return(nil).Maybe()
	buildTrace.On("Fail", mock.Anything, mock.Anything).Return(nil).Maybe()
	buildLogger := buildlogger.New(buildTrace, build.Log(), buildlogger.Options{})

	execObj := &executor{
		AbstractExecutor: executors.AbstractExecutor{
			Build:       build,
			Config:      *build.Runner,
			BuildLogger: buildLogger,
		},
	}

	options := common.ExecutorPrepareOptions{
		Config:  build.Runner,
		Build:   build,
		Context: context.Background(),
	}

	err := execObj.Prepare(options)
	require.NoError(t, err, "Prepare should succeed and load the plugin")
	require.NotNil(t, execObj.plugin, "Plugin interface should be populated")

	fakeScript := "echo 'Integration test script payload'"
	cmd := common.ExecutorCommand{
		Script:  fakeScript,
		Context: context.Background(),
	}

	err = execObj.Run(cmd)
	require.NoError(t, err, "Run should execute without errors")

	execObj.Cleanup()

	if execObj.grpcClient != nil {
		assert.True(t, execObj.grpcClient.Exited(), "Plugin process should be terminated after Cleanup")
	}

	output := traceBuffer.String()
	assert.Contains(t, output, "Stub Plugin: Environment created")
	assert.Contains(t, output, fakeScript)
}
