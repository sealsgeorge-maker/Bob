//go:build !integration

package plugin

import (
	"bytes"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	"gitlab.com/gitlab-org/gitlab-runner/executors"
)

func setupTestExecutor(_ *testing.T) (*executor, *MockExecutorPlugin) {
	mockPlugin := new(MockExecutorPlugin)

	build := &common.Build{
		ProjectRunnerID: 1,
		Job: spec.Job{
			JobInfo: spec.JobInfo{ProjectID: 123},
			Token:   "test-job-token",
			Variables: spec.Variables{
				{Key: "CI_PIPELINE_ID", Value: "456"},
				{Key: "CUSTOM_ENV", Value: "testing"},
			},
		},
	}
	build.ID = 789

	e := &executor{
		AbstractExecutor: executors.AbstractExecutor{
			Build: build,
		},
		plugin: mockPlugin,
	}

	return e, mockPlugin
}

func TestPrepareCredentials(t *testing.T) {
	e, _ := setupTestExecutor(t)
	creds, err := e.prepareCredentials()

	require.NoError(t, err)
	assert.Equal(t, "789", creds.JobID)
	assert.Equal(t, "123", creds.ProjectID)
	assert.Equal(t, "456", creds.Variables["CI_PIPELINE_ID"])
	assert.Equal(t, "testing", creds.Variables["CUSTOM_ENV"])
	assert.NotEmpty(t, creds.StatePayload)
}

type mockExecutionStream struct {
	io.Reader
	io.Writer
}

func (m *mockExecutionStream) Close() error  { return nil }
func (m *mockExecutionStream) ExitCode() int { return 0 }

func TestExecutor_Run(t *testing.T) {
	e, mockPlugin := setupTestExecutor(t)

	expectedReservation := "res-123"
	expectedCreds, _ := e.prepareCredentials()
	expectedOptions := WorkloadOptions{}

	mockPlugin.On("Reserve", mock.Anything).Return(expectedReservation, nil)
	mockPlugin.On("WorkloadOptions", mock.Anything, mock.Anything).Return(expectedOptions, nil)
	mockPlugin.On("Create", mock.Anything, expectedCreds, expectedReservation, mock.Anything, expectedOptions).Return(nil)

	fakeConn := &mockExecutionStream{Reader: &bytes.Buffer{}, Writer: &bytes.Buffer{}}
	mockPlugin.On("Connect", mock.Anything, expectedCreds).Return(fakeConn, nil)
	mockPlugin.On("Unreserve", mock.Anything, expectedReservation).Return(nil)

	cmd := common.ExecutorCommand{
		Script:  "echo 'hello world'",
		Context: t.Context(),
	}
	err := e.Run(cmd)

	require.NoError(t, err)
	mockPlugin.AssertExpectations(t)
}

func TestExecutor_Cleanup(t *testing.T) {
	e, mockPlugin := setupTestExecutor(t)
	expectedCreds, _ := e.prepareCredentials()

	mockPlugin.On("Delete", mock.Anything, expectedCreds).Return(nil)
	e.Cleanup()
	mockPlugin.AssertExpectations(t)
}
