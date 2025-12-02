//go:build !integration

package store

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

func TestFileProvider_Name(t *testing.T) {
	provider := FileProvider()
	assert.Equal(t, "file", provider.Name())
}

func TestFileProvider_Get(t *testing.T) {
	tests := []struct {
		name        string
		config      *common.RunnerConfig
		expectError bool
		errorMsg    string
	}{
		{
			name: "valid config",
			config: &common.RunnerConfig{
				RunnerSettings: common.RunnerSettings{
					Store: &common.StoreConfig{
						File: &common.FileStore{
							Path: stringPtr("/tmp/test-store"),
						},
					},
				},
			},
			expectError: false,
		},
		{
			name: "nil file config",
			config: &common.RunnerConfig{
				RunnerSettings: common.RunnerSettings{
					Store: &common.StoreConfig{
						File: nil,
					},
				},
			},
			expectError: true,
			errorMsg:    "file store path is required",
		},
		{
			name: "nil path",
			config: &common.RunnerConfig{
				RunnerSettings: common.RunnerSettings{
					Store: &common.StoreConfig{
						File: &common.FileStore{
							Path: nil,
						},
					},
				},
			},
			expectError: true,
			errorMsg:    "file store path is required",
		},
		{
			name: "empty path",
			config: &common.RunnerConfig{
				RunnerSettings: common.RunnerSettings{
					Store: &common.StoreConfig{
						File: &common.FileStore{
							Path: stringPtr(""),
						},
					},
				},
			},
			expectError: true,
			errorMsg:    "file store path is required",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			provider := FileProvider()
			store, err := provider.Get(tt.config)

			if tt.expectError {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.errorMsg)
				assert.Nil(t, store)
				return
			}

			require.NoError(t, err)
			assert.NotNil(t, store)
			assert.IsType(t, &jobFileStore{}, store)
		})
	}
}

func TestFileProvider_GetSameInstance(t *testing.T) {
	tempDir := t.TempDir()
	config := &common.RunnerConfig{
		RunnerSettings: common.RunnerSettings{
			Store: &common.StoreConfig{
				File: &common.FileStore{
					Path: &tempDir,
				},
			},
		},
	}

	provider := FileProvider()

	// Get store instance twice
	store1, err := provider.Get(config)
	require.NoError(t, err)

	store2, err := provider.Get(config)
	require.NoError(t, err)

	// Should return the same instance
	assert.Same(t, store1, store2)
}

func TestFileProvider_GetDifferentPaths(t *testing.T) {
	tempDir1 := t.TempDir()
	tempDir2 := t.TempDir()

	config1 := &common.RunnerConfig{
		RunnerSettings: common.RunnerSettings{
			Store: &common.StoreConfig{
				File: &common.FileStore{
					Path: &tempDir1,
				},
			},
		},
	}

	config2 := &common.RunnerConfig{
		RunnerSettings: common.RunnerSettings{
			Store: &common.StoreConfig{
				File: &common.FileStore{
					Path: &tempDir2,
				},
			},
		},
	}

	provider := FileProvider()

	store1, err := provider.Get(config1)
	require.NoError(t, err)

	store2, err := provider.Get(config2)
	require.NoError(t, err)

	// Should return different instances
	assert.NotSame(t, store1, store2)
}

func TestJobFileStore_Update(t *testing.T) {
	tempDir := t.TempDir()
	store := createTestStore(tempDir)

	job := createTestJob(123, "test-token", "test-job", "test")

	err := store.Update(job)
	require.NoError(t, err)

	// Verify file was created
	expectedPath := filepath.Join(tempDir, "123.state")
	assert.FileExists(t, expectedPath)

	// Verify temp file was cleaned up
	tempPath := expectedPath + ".tmp"
	assert.NoFileExists(t, tempPath)
}

func TestJobFileStore_Get(t *testing.T) {
	tempDir := t.TempDir()
	store := createTestStore(tempDir)

	job := createTestJob(456, "get-token", "get-job", "build")

	// First store the job
	err := store.Update(job)
	require.NoError(t, err)

	// Then retrieve it
	retrievedJob, err := store.Get(456)
	require.NoError(t, err)
	require.NotNil(t, retrievedJob)

	// Verify fields match
	assert.Equal(t, job.ID, retrievedJob.ID)
	assert.Equal(t, job.Token, retrievedJob.Token)
	assert.Equal(t, job.GitInfo.RepoURL, retrievedJob.GitInfo.RepoURL)
	assert.Equal(t, job.GitInfo.Ref, retrievedJob.GitInfo.Ref)
	assert.Equal(t, job.GitInfo.Sha, retrievedJob.GitInfo.Sha)
	assert.Equal(t, job.GitInfo.BeforeSha, retrievedJob.GitInfo.BeforeSha)
	assert.Equal(t, job.JobInfo.Name, retrievedJob.JobInfo.Name)
	assert.Equal(t, job.JobInfo.Stage, retrievedJob.JobInfo.Stage)
	assert.Len(t, retrievedJob.Variables, len(job.Variables))
}

func TestJobFileStore_GetNonExistent(t *testing.T) {
	tempDir := t.TempDir()
	store := createTestStore(tempDir)

	job, err := store.Get(999)
	require.NoError(t, err)
	assert.Nil(t, job)
}

func TestJobFileStore_GetFromCache(t *testing.T) {
	tempDir := t.TempDir()
	store := createTestStore(tempDir)

	job := createTestJob(789, "cache-token", "cache-job", "deploy")

	// Store and get first time
	err := store.Update(job)
	require.NoError(t, err)

	firstGet, err := store.Get(789)
	require.NoError(t, err)
	require.NotNil(t, firstGet)

	// Get second time should return cached instance
	secondGet, err := store.Get(789)
	require.NoError(t, err)
	require.NotNil(t, secondGet)

	// Should be the same reference
	assert.Same(t, firstGet, secondGet)
}

func TestJobFileStore_List(t *testing.T) {
	tempDir := t.TempDir()
	store := createTestStore(tempDir)

	// Store multiple jobs
	jobs := []*common.Job{
		createTestJob(100, "token-100", "job-100", "test"),
		createTestJob(200, "token-200", "job-200", "build"),
		createTestJob(300, "token-300", "job-300", "deploy"),
	}

	// Store all jobs
	for _, job := range jobs {
		err := store.Update(job)
		require.NoError(t, err)
	}

	// List all jobs
	listedJobs, err := store.List()
	require.NoError(t, err)
	require.Len(t, listedJobs, 3)

	// Verify all jobs are present (order may vary)
	jobIDs := make(map[int64]bool)
	for _, job := range listedJobs {
		jobIDs[job.ID] = true
	}

	assert.True(t, jobIDs[100])
	assert.True(t, jobIDs[200])
	assert.True(t, jobIDs[300])
}

func TestJobFileStore_ListEmpty(t *testing.T) {
	tempDir := t.TempDir()
	store := createTestStore(tempDir)

	jobs, err := store.List()
	require.NoError(t, err)
	assert.Empty(t, jobs)
}

func TestJobFileStore_Remove(t *testing.T) {
	tempDir := t.TempDir()
	store := createTestStore(tempDir)

	job := createTestJob(999, "remove-token", "remove-job", "cleanup")

	// Store the job
	err := store.Update(job)
	require.NoError(t, err)

	// Verify file exists
	expectedPath := filepath.Join(tempDir, "999.state")
	assert.FileExists(t, expectedPath)

	// Remove the job
	err = store.Remove(job)
	require.NoError(t, err)

	// Verify file was removed
	assert.NoFileExists(t, expectedPath)

	// Verify job cannot be retrieved
	retrievedJob, err := store.Get(999)
	require.NoError(t, err)
	assert.Nil(t, retrievedJob)
}

func TestJobFileStore_RemoveNonExistent(t *testing.T) {
	tempDir := t.TempDir()
	store := createTestStore(tempDir)

	job := createTestJob(888, "nonexistent-token", "nonexistent-job", "test")

	// Try to remove a job that was never stored
	err := store.Remove(job)
	require.NoError(t, err) // Should not error even if file doesn't exist
}

func TestJobFileStore_Request(t *testing.T) {
	tempDir := t.TempDir()
	store := createTestStore(tempDir)

	// Create and store test jobs
	jobs := []*common.Job{
		createTestJob(1001, "pending-token", "pending-job", "test"),
		createTestJob(1002, "running-token", "running-job", "build"),
		createTestJob(1003, "success-token", "success-job", "deploy"),
	}

	// Store all jobs
	for _, job := range jobs {
		err := store.Update(job)
		require.NoError(t, err)
	}

	// Request should return a job (depends on filter implementation)
	requestedJob, err := store.Request()
	require.NoError(t, err)

	// The specific job returned depends on the filter implementation
	// At minimum, verify we get a valid job back if any are available
	if requestedJob != nil {
		assert.Contains(t, []int64{1001, 1002, 1003}, requestedJob.ID)
	}
}

func TestJobFileStore_RequestEmpty(t *testing.T) {
	tempDir := t.TempDir()
	store := createTestStore(tempDir)

	// Request from empty store
	job, err := store.Request()
	require.NoError(t, err)
	assert.Nil(t, job)
}

func TestFileStoreJobScanner_Empty(t *testing.T) {
	tempDir := t.TempDir()
	codec := gobJobCodec{}

	scanner, err := newFileStoreJobScanner(tempDir, codec)
	require.NoError(t, err)

	// Should not scan anything
	assert.False(t, scanner.Scan())
}

func TestFileStoreJobScanner_NonExistentDir(t *testing.T) {
	nonExistentDir := "/non/existent/directory"
	codec := gobJobCodec{}

	scanner, err := newFileStoreJobScanner(nonExistentDir, codec)
	require.Error(t, err)
	assert.Nil(t, scanner)
	assert.Contains(t, err.Error(), "job scanner reading store path")
}

func TestFileStoreJobScanner_WithJobs(t *testing.T) {
	tempDir := t.TempDir()
	store := createTestStore(tempDir)

	// Create and store a test job
	job := createTestJob(2001, "scanner-token", "scanner-job", "test")

	err := store.Update(job)
	require.NoError(t, err)

	// Test scanner directly
	codec := gobJobCodec{}
	scanner, err := newFileStoreJobScanner(tempDir, codec)
	require.NoError(t, err)

	// Should find one job
	assert.True(t, scanner.Scan())

	scannedJob, err := scanner.Job()
	require.NoError(t, err)
	require.NotNil(t, scannedJob)
	assert.Equal(t, job.ID, scannedJob.ID)

	// Should not have more jobs
	assert.False(t, scanner.Scan())
}

func TestJobFileStore_CorruptedFile(t *testing.T) {
	tempDir := t.TempDir()
	store := createTestStore(tempDir)

	// Create a corrupted file
	corruptedPath := filepath.Join(tempDir, "corrupted.state")
	err := os.WriteFile(corruptedPath, []byte("corrupted data"), 0600)
	require.NoError(t, err)

	// List should skip corrupted files
	jobs, err := store.List()
	require.NoError(t, err)
	assert.Empty(t, jobs) // Should skip the corrupted file

	// Request should skip corrupted files
	job, err := store.Request()
	require.NoError(t, err)
	assert.Nil(t, job) // Should skip the corrupted file
}

func TestJobFileStore_ConcurrentOperations(t *testing.T) {
	tempDir := t.TempDir()
	store := createTestStore(tempDir)

	job := createTestJob(3001, "concurrent-token", "concurrent-job", "test")

	// Store the job
	err := store.Update(job)
	require.NoError(t, err)

	// Multiple concurrent reads should work (mutex protection)
	done := make(chan bool, 3)
	errors := make(chan error, 3)

	for i := 0; i < 3; i++ {
		go func() {
			retrievedJob, err := store.Get(3001)
			if err != nil {
				errors <- err
				return
			}
			if retrievedJob == nil || retrievedJob.ID != 3001 {
				errors <- fmt.Errorf("unexpected job result")
				return
			}
			done <- true
		}()
	}

	// Wait for all goroutines
	for i := 0; i < 3; i++ {
		select {
		case <-done:
			// Success
		case err := <-errors:
			t.Fatalf("Concurrent operation failed: %v", err)
		}
	}
}

func TestJobFileStore_RequestWithDeletion(t *testing.T) {
	tempDir := t.TempDir()

	config := &common.StoreConfig{
		File: &common.FileStore{
			Path: &tempDir,
		},
		HealthTimeout: ptr(5),    // 5 seconds
		StaleTimeout:  ptr(3600), // 1 hour
		MaxRetries:    ptr(3),
	}
	logger := logrus.New()
	logger.SetLevel(logrus.WarnLevel)
	store := newJobFileStore(tempDir, config, logger)

	// Create a failed job that should be deleted
	failedJob := createTestJob(2001, "failed-token", "failed-job", "test")
	failedJob.State.SetBuildState(common.BuildRunRuntimeFailed)

	// Create a resumable job (stale health, has retries)
	resumableJob := createTestJob(2002, "resume-token", "resume-job", "build")
	resumableJob.State.SetBuildState(common.BuildRunRuntimeRunning)

	// Set stale health for both jobs
	now := time.Now()
	encoded1 := &common.EncodedJobRuntimeState{
		Retries:       0,
		BuildState:    common.BuildRunRuntimeFailed,
		Stage:         common.BuildStageGetSources,
		HealthCheckAt: now.Add(-10 * time.Second),
		StartedAt:     now.Add(-1 * time.Hour),
		SentTrace:     0,
	}
	state1, _ := encoded1.FromEncoded()
	failedJob.State = state1

	encoded2 := &common.EncodedJobRuntimeState{
		Retries:       1,
		BuildState:    common.BuildRunRuntimeRunning,
		Stage:         common.BuildStageGetSources,
		HealthCheckAt: now.Add(-10 * time.Second),
		StartedAt:     now.Add(-30 * time.Minute),
		SentTrace:     0,
	}
	state2, _ := encoded2.FromEncoded()
	resumableJob.State = state2

	// Store both jobs
	err := store.Update(failedJob)
	require.NoError(t, err)
	err = store.Update(resumableJob)
	require.NoError(t, err)

	// Request should delete failed job and return resumable job
	job, err := store.Request()
	require.NoError(t, err)
	require.NotNil(t, job)
	assert.Equal(t, int64(2002), job.ID)

	// Verify failed job was deleted
	deletedJob, err := store.Get(2001)
	require.NoError(t, err)
	assert.Nil(t, deletedJob)

	// Verify resumable job still exists
	existingJob, err := store.Get(2002)
	require.NoError(t, err)
	assert.NotNil(t, existingJob)
}

func TestJobFileStore_RequestWithCache(t *testing.T) {
	tempDir := t.TempDir()

	config := &common.StoreConfig{
		File: &common.FileStore{
			Path: &tempDir,
		},
		HealthTimeout: ptr(5),
		StaleTimeout:  ptr(3600),
		MaxRetries:    ptr(3),
	}
	logger := logrus.New()
	logger.SetLevel(logrus.WarnLevel)
	store := newJobFileStore(tempDir, config, logger)

	// Create a resumable job
	job := createTestJob(3001, "cache-token", "cache-job", "test")
	job.State.SetBuildState(common.BuildRunRuntimeRunning)

	now := time.Now()
	encoded := &common.EncodedJobRuntimeState{
		Retries:       0,
		BuildState:    common.BuildRunRuntimeRunning,
		Stage:         common.BuildStageGetSources,
		HealthCheckAt: now.Add(-10 * time.Second),
		StartedAt:     now.Add(-30 * time.Minute),
		SentTrace:     0,
	}
	state, _ := encoded.FromEncoded()
	job.State = state

	err := store.Update(job)
	require.NoError(t, err)

	// First Request should cache the job
	firstRequest, err := store.Request()
	require.NoError(t, err)
	require.NotNil(t, firstRequest)
	assert.Equal(t, int64(3001), firstRequest.ID)

	// Second Request should return cached reference
	secondRequest, err := store.Request()
	require.NoError(t, err)
	require.NotNil(t, secondRequest)
	assert.Equal(t, int64(3001), secondRequest.ID)

	// Verify both are same instance (cached)
	assert.Same(t, firstRequest, secondRequest)
}

func TestValidateStorePath(t *testing.T) {
	tests := []struct {
		name    string
		path    string
		wantErr bool
		errMsg  string
	}{
		{
			name:    "valid absolute path",
			path:    "/var/lib/gitlab-runner/store",
			wantErr: false,
		},
		{
			name:    "valid path with variables",
			path:    "/var/lib/gitlab-runner/store-${CI_RUNNER_SHORT_TOKEN}",
			wantErr: false,
		},
		{
			name:    "empty path",
			path:    "",
			wantErr: true,
			errMsg:  "file store path is required",
		},
		{
			name:    "relative path",
			path:    "./store",
			wantErr: true,
			errMsg:  "path must be absolute",
		},
		{
			name:    "path with directory traversal",
			path:    "/var/lib/../../../etc/passwd",
			wantErr: true,
			errMsg:  "path contains '..' traversal",
		},
		{
			name:    "path with hidden traversal",
			path:    "/var/lib/gitlab-runner/..hidden../store",
			wantErr: true,
			errMsg:  "path contains '..' traversal",
		},
		{
			name:    "path with invalid characters",
			path:    "/var/lib/gitlab-runner/store;rm -rf /",
			wantErr: true,
			errMsg:  "path contains invalid character",
		},
		{
			name:    "path to sensitive directory etc",
			path:    "/etc/gitlab-runner/store",
			wantErr: true,
			errMsg:  "path attempts to use sensitive directory",
		},
		{
			name:    "path to sensitive directory proc",
			path:    "/proc/self/environ",
			wantErr: true,
			errMsg:  "path attempts to use sensitive directory",
		},
		{
			name:    "path to sensitive directory sys",
			path:    "/sys/kernel/security",
			wantErr: true,
			errMsg:  "path attempts to use sensitive directory",
		},
		{
			name:    "path to sensitive directory root",
			path:    "/root/.ssh",
			wantErr: true,
			errMsg:  "path attempts to use sensitive directory",
		},
		{
			name:    "valid path with dots in filename",
			path:    "/var/lib/gitlab-runner/store.backup",
			wantErr: false,
		},
		{
			name:    "valid path with underscores and dashes",
			path:    "/var/lib/gitlab-runner/store-prod_001",
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateStorePath(tt.path)
			if tt.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.errMsg)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestFileProvider_GetWithPathValidation(t *testing.T) {
	provider := FileProvider().(*fileStoreProvider)

	tests := []struct {
		name    string
		path    string
		wantErr bool
		errMsg  string
	}{
		{
			name:    "directory traversal attempt",
			path:    "/var/lib/../../../etc/passwd",
			wantErr: true,
			errMsg:  "path contains '..' traversal",
		},
		{
			name:    "invalid characters in path",
			path:    "/tmp/store;echo hacked",
			wantErr: true,
			errMsg:  "path contains invalid character",
		},
		{
			name:    "sensitive directory access",
			path:    "/etc/sensitive",
			wantErr: true,
			errMsg:  "path attempts to use sensitive directory",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := &common.RunnerConfig{
				RunnerSettings: common.RunnerSettings{
					Store: &common.StoreConfig{
						File: &common.FileStore{
							Path: &tt.path,
						},
					},
					Environment: []string{},
				},
			}

			store, err := provider.Get(config)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.errMsg)
			assert.Nil(t, store)
		})
	}
}

func TestJobFileStore_GetWithCorruptedFiles(t *testing.T) {
	tempDir := t.TempDir()
	store := createTestStore(tempDir)

	// Create a valid job first
	validJob := createTestJob(4001, "valid-token", "valid-job", "test")
	err := store.Update(validJob)
	require.NoError(t, err)

	// Create a corrupted file
	corruptedPath := filepath.Join(tempDir, "4002.state")
	err = os.WriteFile(corruptedPath, []byte("corrupted data"), 0600)
	require.NoError(t, err)

	// Get should skip corrupted file and find valid job
	job, err := store.Get(4001)
	require.NoError(t, err)
	require.NotNil(t, job)
	assert.Equal(t, int64(4001), job.ID)

	// Get for corrupted job should return nil
	job, err = store.Get(4002)
	require.NoError(t, err)
	assert.Nil(t, job)
}

func TestJobFileStore_UpdateFileErrors(t *testing.T) {
	tempDir := t.TempDir()
	store := createTestStore(tempDir)

	job := createTestJob(5001, "error-token", "error-job", "test")

	// Remove the directory to cause file creation error
	err := os.RemoveAll(tempDir)
	require.NoError(t, err)

	// Update should fail because directory doesn't exist
	err = store.Update(job)
	require.Error(t, err)
}

func TestJobFileStore_RemoveNonExistentFiles(t *testing.T) {
	tempDir := t.TempDir()
	store := createTestStore(tempDir)

	// Try to remove a job that was never created
	job := createTestJob(6001, "nonexist-token", "nonexist-job", "test")

	// Remove should succeed even if files don't exist
	err := store.Remove(job)
	require.NoError(t, err)
}

// Helper functions

func createTestStore(tempDir string) *jobFileStore {
	config := &common.StoreConfig{
		File: &common.FileStore{
			Path: &tempDir,
		},
	}
	logger := logrus.New()
	logger.SetLevel(logrus.WarnLevel) // Reduce noise in tests
	return newJobFileStore(tempDir, config, logger)
}

func createTestJob(id int64, token, name, stage string) *common.Job {
	return common.NewJob(&common.JobResponse{
		ID:    id,
		Token: token,
		JobInfo: common.JobInfo{
			Name:  name,
			Stage: stage,
		},
		GitInfo: common.GitInfo{
			RepoURL:   fmt.Sprintf("https://example.com/repo-%d.git", id),
			Ref:       "refs/heads/main",
			Sha:       fmt.Sprintf("sha%d", id),
			BeforeSha: fmt.Sprintf("before%d", id),
		},
		Variables: common.JobVariables{
			{Key: "CI_JOB_ID", Value: fmt.Sprintf("%d", id)},
			{Key: "CI_COMMIT_SHA", Value: fmt.Sprintf("sha%d", id)},
		},
	})
}

func stringPtr(s string) *string {
	return &s
}
