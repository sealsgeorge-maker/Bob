//go:build !integration

package commands

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/executors"
	"gitlab.com/gitlab-org/gitlab-runner/store"
)

// Helper to register a test executor provider with fault tolerance support
func setupTestExecutorProvider(t *testing.T) {
	// Create a mock executor provider with Store support (similar to kubernetes executor)
	provider := executors.DefaultExecutorProvider{
		Creator: func() common.Executor {
			return nil // We don't need actual executor creation for store tests
		},
		DefaultShellName: "bash", // Required for executor registration
		FeaturesUpdater: func(features *common.FeaturesInfo) {
			// Minimal features setup for testing
		},
		StoreProvider: common.NewCompoundStoreProvider(store.FileProvider()),
	}

	common.RegisterExecutorProviderForTest(t, "test-executor", provider)
}

// Helper to create a temporary config file for testing
func createTestConfigFile(t *testing.T, runner *common.RunnerConfig) string {
	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "config.toml")

	config := &common.Config{
		Runners: []*common.RunnerConfig{runner},
	}

	err := config.SaveConfig(configPath)
	require.NoError(t, err)

	return configPath
}

func TestStoreListJobsCommand_Execute_GetSpecificJob(t *testing.T) {
	// Register test executor provider with Store support
	setupTestExecutorProvider(t)

	// Create a temporary store directory
	storeDir := t.TempDir()

	// Create test fixtures with Store configured BEFORE saving config
	runner := &common.RunnerConfig{
		Name: "test-runner",
		RunnerCredentials: common.RunnerCredentials{
			URL:   "https://gitlab.com",
			Token: "test-token",
		},
		RunnerSettings: common.RunnerSettings{
			Executor: "test-executor",
			Store: &common.StoreConfig{
				Name: "file",
				File: &common.FileStore{
					Path: &storeDir,
				},
			},
		},
	}

	// Save config file with Store already configured
	configPath := createTestConfigFile(t, runner)

	// Create a job to retrieve
	testJob := common.NewJob(&common.JobResponse{
		ID:    12345,
		Token: "secret-token",
		JobInfo: common.JobInfo{
			Name:  "test-job",
			Stage: "test",
		},
		Variables: common.JobVariables{
			{Key: "SECRET_VAR", Value: "secret-value"},
		},
		Credentials: []common.Credentials{
			{Type: "registry", URL: "https://registry.example.com"},
		},
	})

	// Get the store from the executor provider (same as command does)
	provider := common.GetExecutorProvider(runner.Executor)
	require.NotNil(t, provider)

	jobStore, err := provider.GetStore(runner)
	require.NoError(t, err)
	require.NotNil(t, jobStore)

	// Save the job to the store
	err = jobStore.Update(testJob)
	require.NoError(t, err)

	// Execute the command
	cmd := &StoreListJobsCommand{
		ConfigFile: configPath,
		Runner:     "test-runner",
		JobID:      12345,
	}

	// Capture stdout
	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	// Execute (note: this will use logrus.Fatalln on error, so we can only test success cases)
	cmd.Execute(nil)

	// Restore stdout
	w.Close()
	os.Stdout = oldStdout

	var buf bytes.Buffer
	_, err = buf.ReadFrom(r)
	require.NoError(t, err)
	output := buf.String()

	// Verify output is valid JSON
	var result common.Job
	err = json.Unmarshal([]byte(output), &result)
	require.NoError(t, err)

	// Verify job data
	assert.Equal(t, int64(12345), result.ID)
	assert.Equal(t, "test-job", result.JobInfo.Name)

	// Verify sensitive data was sanitized
	assert.Empty(t, result.Token, "Token should be sanitized")
	assert.Empty(t, result.JobResponse.Variables, "Variables should be sanitized")
	assert.Empty(t, result.JobResponse.Credentials, "Credentials should be sanitized")
}

func TestStoreListJobsCommand_Execute_ListAllJobs(t *testing.T) {
	// Register test executor provider with Store support
	setupTestExecutorProvider(t)

	// Create a temporary store directory
	storeDir := t.TempDir()

	// Create test fixtures
	runner := &common.RunnerConfig{
		Name: "test-runner",
		RunnerCredentials: common.RunnerCredentials{
			URL:   "https://gitlab.com",
			Token: "test-token",
		},
		RunnerSettings: common.RunnerSettings{
			Executor: "test-executor",
			Store: &common.StoreConfig{
				Name: "file",
				File: &common.FileStore{
					Path: &storeDir,
				},
			},
		},
	}

	configPath := createTestConfigFile(t, runner)

	// Get the store from the executor provider
	provider := common.GetExecutorProvider(runner.Executor)
	require.NotNil(t, provider)

	jobStore, err := provider.GetStore(runner)
	require.NoError(t, err)
	require.NotNil(t, jobStore)

	jobs := []*common.Job{
		common.NewJob(&common.JobResponse{
			ID:    100,
			Token: "token-1",
			JobInfo: common.JobInfo{
				Name:  "job-1",
				Stage: "build",
			},
			Variables: common.JobVariables{
				{Key: "VAR1", Value: "value1"},
			},
		}),
		common.NewJob(&common.JobResponse{
			ID:    200,
			Token: "token-2",
			JobInfo: common.JobInfo{
				Name:  "job-2",
				Stage: "test",
			},
			Variables: common.JobVariables{
				{Key: "VAR2", Value: "value2"},
			},
		}),
	}

	// Save jobs to store
	for _, job := range jobs {
		err := jobStore.Update(job)
		require.NoError(t, err)
	}

	// Execute the command (without JobID to list all)
	cmd := &StoreListJobsCommand{
		ConfigFile: configPath,
		Runner:     "test-runner",
		JobID:      0, // No specific job ID, list all
	}

	// Capture stdout
	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	// Execute
	cmd.Execute(nil)

	// Restore stdout
	w.Close()
	os.Stdout = oldStdout

	var buf bytes.Buffer
	_, err = buf.ReadFrom(r)
	require.NoError(t, err)
	output := buf.String()

	// Verify output is valid JSON array
	var results []common.Job
	err = json.Unmarshal([]byte(output), &results)
	require.NoError(t, err)

	// Verify we got both jobs
	assert.Len(t, results, 2)

	// Verify job IDs
	ids := []int64{results[0].ID, results[1].ID}
	assert.Contains(t, ids, int64(100))
	assert.Contains(t, ids, int64(200))

	// Verify all jobs have sanitized sensitive data
	for _, result := range results {
		assert.Empty(t, result.Token, "Token should be sanitized")
		assert.Empty(t, result.JobResponse.Variables, "Variables should be sanitized")
		assert.Empty(t, result.JobResponse.Credentials, "Credentials should be sanitized")
	}
}

func TestStoreListJobsCommand_Execute_EmptyStore(t *testing.T) {
	// Register test executor provider with Store support
	setupTestExecutorProvider(t)

	// Create a temporary store directory (empty)
	storeDir := t.TempDir()

	// Create test fixtures
	runner := &common.RunnerConfig{
		Name: "test-runner",
		RunnerCredentials: common.RunnerCredentials{
			URL:   "https://gitlab.com",
			Token: "test-token",
		},
		RunnerSettings: common.RunnerSettings{
			Executor: "test-executor",
			Store: &common.StoreConfig{
				Name: "file",
				File: &common.FileStore{
					Path: &storeDir,
				},
			},
		},
	}

	configPath := createTestConfigFile(t, runner)

	// Execute the command to list all jobs from empty store
	cmd := &StoreListJobsCommand{
		ConfigFile: configPath,
		Runner:     "test-runner",
		JobID:      0,
	}

	// Capture stdout
	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	// Execute
	cmd.Execute(nil)

	// Restore stdout
	w.Close()
	os.Stdout = oldStdout

	var buf bytes.Buffer
	_, err := buf.ReadFrom(r)
	require.NoError(t, err)
	output := buf.String()

	// Verify output is valid JSON array (empty)
	var results []common.Job
	err = json.Unmarshal([]byte(output), &results)
	require.NoError(t, err)

	// Verify empty list
	assert.Empty(t, results)
}

func TestStoreListJobsCommand_Execute_WithRunnerFilter(t *testing.T) {
	// Register test executor provider with Store support
	setupTestExecutorProvider(t)

	tempDir := t.TempDir()

	// Create store directory for runner-1
	storeDir1 := filepath.Join(tempDir, "store-1")
	err := os.MkdirAll(storeDir1, 0755)
	require.NoError(t, err)

	// Create test fixtures with multiple runners
	runner1 := &common.RunnerConfig{
		Name: "runner-1",
		RunnerSettings: common.RunnerSettings{
			Executor: "test-executor",
			Store: &common.StoreConfig{
				Name: "file",
				File: &common.FileStore{
					Path: &storeDir1,
				},
			},
		},
	}

	runner2 := &common.RunnerConfig{
		Name: "runner-2",
		RunnerCredentials: common.RunnerCredentials{
			URL:   "https://gitlab.com",
			Token: "test-token",
		},
		RunnerSettings: common.RunnerSettings{
			Executor: "test-executor",
		},
	}

	configPath := filepath.Join(tempDir, "config.toml")

	config := &common.Config{
		Runners: []*common.RunnerConfig{runner1, runner2},
	}

	err = config.SaveConfig(configPath)
	require.NoError(t, err)

	// Get the store for runner-1
	provider := common.GetExecutorProvider(runner1.Executor)
	require.NotNil(t, provider)

	jobStore1, err := provider.GetStore(runner1)
	require.NoError(t, err)
	require.NotNil(t, jobStore1)

	// Create a job for runner-1
	testJob := common.NewJob(&common.JobResponse{
		ID:    123,
		Token: "token",
		JobInfo: common.JobInfo{
			Name:  "runner-1-job",
			Stage: "test",
		},
	})
	err = jobStore1.Update(testJob)
	require.NoError(t, err)

	// Execute command targeting runner-1 specifically
	cmd := &StoreListJobsCommand{
		ConfigFile: configPath,
		Runner:     "runner-1",
		JobID:      0,
	}

	// Capture stdout
	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	// Execute
	cmd.Execute(nil)

	// Restore stdout
	w.Close()
	os.Stdout = oldStdout

	var buf bytes.Buffer
	_, err = buf.ReadFrom(r)
	require.NoError(t, err)
	output := buf.String()

	// Verify output
	var results []common.Job
	err = json.Unmarshal([]byte(output), &results)
	require.NoError(t, err)

	// Should only have runner-1's job
	assert.Len(t, results, 1)
	assert.Equal(t, int64(123), results[0].ID)
	assert.Equal(t, "runner-1-job", results[0].JobInfo.Name)
}

func TestStoreListJobsCommand_Execute_FirstRunnerWhenNoFilter(t *testing.T) {
	// Register test executor provider with Store support
	setupTestExecutorProvider(t)

	tempDir := t.TempDir()

	// Create store directory for first runner
	storeDir := filepath.Join(tempDir, "store")
	err := os.MkdirAll(storeDir, 0755)
	require.NoError(t, err)

	// Create test fixtures with multiple runners
	runner1 := &common.RunnerConfig{
		Name: "first-runner",
		RunnerSettings: common.RunnerSettings{
			Executor: "test-executor",
			Store: &common.StoreConfig{
				Name: "file",
				File: &common.FileStore{
					Path: &storeDir,
				},
			},
		},
	}

	runner2 := &common.RunnerConfig{
		Name: "second-runner",
		RunnerCredentials: common.RunnerCredentials{
			URL:   "https://gitlab.com",
			Token: "test-token",
		},
		RunnerSettings: common.RunnerSettings{
			Executor: "test-executor",
		},
	}

	configPath := filepath.Join(tempDir, "config.toml")

	config := &common.Config{
		Runners: []*common.RunnerConfig{runner1, runner2},
	}

	err = config.SaveConfig(configPath)
	require.NoError(t, err)

	// Get the store for first runner
	provider := common.GetExecutorProvider(runner1.Executor)
	require.NotNil(t, provider)

	jobStore, err := provider.GetStore(runner1)
	require.NoError(t, err)
	require.NotNil(t, jobStore)

	// Create a job for first runner
	testJob := common.NewJob(&common.JobResponse{
		ID:    999,
		Token: "token",
		JobInfo: common.JobInfo{
			Name:  "first-runner-job",
			Stage: "test",
		},
	})
	err = jobStore.Update(testJob)
	require.NoError(t, err)

	// Execute command WITHOUT runner filter (should use first runner)
	cmd := &StoreListJobsCommand{
		ConfigFile: configPath,
		Runner:     "", // No runner specified, should use first one
		JobID:      0,
	}

	// Capture stdout
	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	// Execute
	cmd.Execute(nil)

	// Restore stdout
	w.Close()
	os.Stdout = oldStdout

	var buf bytes.Buffer
	_, err = buf.ReadFrom(r)
	require.NoError(t, err)
	output := buf.String()

	// Verify output
	var results []common.Job
	err = json.Unmarshal([]byte(output), &results)
	require.NoError(t, err)

	// Should have first runner's job
	assert.Len(t, results, 1)
	assert.Equal(t, int64(999), results[0].ID)
	assert.Equal(t, "first-runner-job", results[0].JobInfo.Name)
}

func TestStoreListJobsCommand_SanitizesCredentials(t *testing.T) {
	// Register test executor provider with Store support
	setupTestExecutorProvider(t)

	// Create a temporary store directory
	storeDir := t.TempDir()

	// Verify that sensitive data is properly removed from output
	runner := &common.RunnerConfig{
		Name: "test-runner",
		RunnerSettings: common.RunnerSettings{
			Executor: "test-executor",
			Store: &common.StoreConfig{
				Name: "file",
				File: &common.FileStore{
					Path: &storeDir,
				},
			},
		},
	}

	configPath := createTestConfigFile(t, runner)

	// Create a job with sensitive data
	testJob := common.NewJob(&common.JobResponse{
		ID:    555,
		Token: "super-secret-token",
		JobInfo: common.JobInfo{
			Name:  "sensitive-job",
			Stage: "deploy",
		},
		Variables: common.JobVariables{
			{Key: "DB_PASSWORD", Value: "super-secret-password"},
			{Key: "API_KEY", Value: "api-key-12345"},
		},
		Credentials: []common.Credentials{
			{Type: "registry", URL: "https://registry.example.com", Username: "user", Password: "pass"},
		},
	})

	// Get the store and save the job
	provider := common.GetExecutorProvider(runner.Executor)
	require.NotNil(t, provider)

	jobStore, err := provider.GetStore(runner)
	require.NoError(t, err)
	require.NotNil(t, jobStore)

	err = jobStore.Update(testJob)
	require.NoError(t, err)

	// Execute the command
	cmd := &StoreListJobsCommand{
		ConfigFile: configPath,
		Runner:     "test-runner",
		JobID:      555,
	}

	// Capture stdout
	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	// Execute
	cmd.Execute(nil)

	// Restore stdout
	w.Close()
	os.Stdout = oldStdout

	var buf bytes.Buffer
	_, err = buf.ReadFrom(r)
	require.NoError(t, err)
	output := buf.String()

	// Verify sensitive data is NOT in output
	assert.NotContains(t, output, "super-secret-token")
	assert.NotContains(t, output, "super-secret-password")
	assert.NotContains(t, output, "api-key-12345")
	assert.NotContains(t, output, "registry.example.com")

	// Verify output is still valid JSON
	var result common.Job
	err = json.Unmarshal([]byte(output), &result)
	require.NoError(t, err)

	// Verify sanitization was applied
	assert.Empty(t, result.Token)
	assert.Empty(t, result.JobResponse.Variables)
	assert.Empty(t, result.JobResponse.Credentials)
}

// Note: Testing error cases (invalid config, non-existent runner, unknown executor)
// is difficult because the command uses logrus.Fatalln which terminates the process.
// These would require integration tests or refactoring the command to return errors
// instead of calling Fatal.
