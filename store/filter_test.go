//go:build !integration

package store

import (
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"gitlab.com/gitlab-org/gitlab-runner/common"
)

func TestNewCanResumeJobFilter(t *testing.T) {
	now := time.Now()

	tests := map[string]struct {
		config       *common.StoreConfig
		job          *common.Job
		expectedPass bool
	}{
		"running job with stale health check and retries available": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5), // 5 seconds
				MaxRetries:    ptr(3),
			},
			job: createJobWithState(
				common.BuildRunRuntimeRunning,
				now.Add(-10*time.Second), // Health check 10 seconds ago
				0,                        // 0 retries
			),
			expectedPass: true,
		},
		"pending job with stale health check and retries available": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5), // seconds
				MaxRetries:    ptr(3),
			},
			job: createJobWithState(
				common.BuildRunStatePending,
				now.Add(-10*time.Second), // Health check 10 seconds ago
				0,                        // 0 retries
			),
			expectedPass: true,
		},
		"running job with recent health check": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5), // seconds
				MaxRetries:    ptr(3),
			},
			job: createJobWithState(
				common.BuildRunRuntimeRunning,
				now.Add(-2*time.Second), // Health check 2 seconds ago (within timeout)
				0,
			),
			expectedPass: false,
		},
		"running job at max retries": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5), // seconds
				MaxRetries:    ptr(3),
			},
			job: createJobWithState(
				common.BuildRunRuntimeRunning,
				now.Add(-10*time.Second),
				3, // At max retries
			),
			expectedPass: false,
		},
		"running job exceeding max retries": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5), // seconds
				MaxRetries:    ptr(3),
			},
			job: createJobWithState(
				common.BuildRunRuntimeRunning,
				now.Add(-10*time.Second),
				4, // Exceeded max retries
			),
			expectedPass: false,
		},
		"success job should not be resumed": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5), // seconds
				MaxRetries:    ptr(3),
			},
			job: createJobWithState(
				common.BuildRunRuntimeSuccess,
				now.Add(-10*time.Second),
				0,
			),
			expectedPass: false,
		},
		"failed job should not be resumed": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5), // seconds
				MaxRetries:    ptr(3),
			},
			job: createJobWithState(
				common.BuildRunRuntimeFailed,
				now.Add(-10*time.Second),
				0,
			),
			expectedPass: false,
		},
		"canceled job should not be resumed": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5), // seconds
				MaxRetries:    ptr(3),
			},
			job: createJobWithState(
				common.BuildRunRuntimeCanceled,
				now.Add(-10*time.Second),
				0,
			),
			expectedPass: false,
		},
		"running job exactly at health timeout boundary": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5), // seconds
				MaxRetries:    ptr(3),
			},
			job: createJobWithState(
				common.BuildRunRuntimeRunning,
				now.Add(-5*time.Second), // Exactly at boundary
				0,
			),
			expectedPass: true, // time.Since() includes execution time, so actually > boundary
		},
		"running job just past health timeout boundary": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5), // seconds
				MaxRetries:    ptr(3),
			},
			job: createJobWithState(
				common.BuildRunRuntimeRunning,
				now.Add(-5*time.Second).Add(-1*time.Millisecond), // Just past boundary
				0,
			),
			expectedPass: true,
		},
		"running job with zero max retries": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5), // seconds
				MaxRetries:    ptr(0),
			},
			job: createJobWithState(
				common.BuildRunRuntimeRunning,
				now.Add(-10*time.Second),
				0,
			),
			expectedPass: true, // MaxRetries=0 defaults to 10, so retries available
		},
		"running job with high retry limit": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5), // seconds
				MaxRetries:    ptr(100),
			},
			job: createJobWithState(
				common.BuildRunRuntimeRunning,
				now.Add(-10*time.Second),
				50, // Halfway through retries
			),
			expectedPass: true,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			logger := logrus.New()
			filter := newCanResumeJobFilter(tt.config, logger)
			result := filter(tt.job)
			assert.Equal(t, tt.expectedPass, result)
		})
	}
}

func TestNewCanDeleteJobFilter(t *testing.T) {
	now := time.Now()

	tests := map[string]struct {
		config       *common.StoreConfig
		job          *common.Job
		expectedPass bool
	}{
		"failed job should be deleted": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5),    // seconds
				StaleTimeout:  ptr(3600), // 1 hour in seconds
				MaxRetries:    ptr(3),
			},
			job: createJobWithState(
				common.BuildRunRuntimeFailed,
				now.Add(-1*time.Minute),
				0,
			),
			expectedPass: true,
		},
		"canceled job should be deleted": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5),    // seconds
				StaleTimeout:  ptr(3600), // 1 hour in seconds
				MaxRetries:    ptr(3),
			},
			job: createJobWithState(
				common.BuildRunRuntimeCanceled,
				now.Add(-1*time.Minute),
				0,
			),
			expectedPass: true,
		},
		"terminated job should be deleted": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5),    // seconds
				StaleTimeout:  ptr(3600), // 1 hour in seconds
				MaxRetries:    ptr(3),
			},
			job: createJobWithState(
				common.BuildRunRuntimeTerminated,
				now.Add(-1*time.Minute),
				0,
			),
			expectedPass: true,
		},
		"timed out job should be deleted": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5),    // seconds
				StaleTimeout:  ptr(3600), // 1 hour in seconds
				MaxRetries:    ptr(3),
			},
			job: createJobWithState(
				common.BuildRunRuntimeTimedout,
				now.Add(-1*time.Minute),
				0,
			),
			expectedPass: true,
		},
		"stale running job should be deleted": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5),    // seconds
				StaleTimeout:  ptr(3600), // 1 hour in seconds
				MaxRetries:    ptr(3),
			},
			job: createJobWithState(
				common.BuildRunRuntimeRunning,
				now.Add(-2*time.Hour), // Stale (> 1 hour)
				0,
			),
			expectedPass: true,
		},
		"stale success job should be deleted": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5),    // seconds
				StaleTimeout:  ptr(3600), // 1 hour in seconds
				MaxRetries:    ptr(3),
			},
			job: createJobWithState(
				common.BuildRunRuntimeSuccess,
				now.Add(-2*time.Hour), // Stale
				0,
			),
			expectedPass: true,
		},
		"job at max retries with stale health should be deleted": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5),    // seconds
				StaleTimeout:  ptr(3600), // 1 hour in seconds
				MaxRetries:    ptr(3),
			},
			job: createJobWithState(
				common.BuildRunRuntimeRunning,
				now.Add(-10*time.Second), // Past health timeout
				3,                        // At max retries
			),
			expectedPass: true,
		},
		"job exceeding max retries with stale health should be deleted": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5),    // seconds
				StaleTimeout:  ptr(3600), // 1 hour in seconds
				MaxRetries:    ptr(3),
			},
			job: createJobWithState(
				common.BuildRunRuntimeRunning,
				now.Add(-10*time.Second),
				5, // Exceeded max retries
			),
			expectedPass: true,
		},
		"running job with recent health and retries available": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5),    // seconds
				StaleTimeout:  ptr(3600), // 1 hour in seconds
				MaxRetries:    ptr(3),
			},
			job: createJobWithState(
				common.BuildRunRuntimeRunning,
				now.Add(-2*time.Second), // Recent health check
				1,                       // Has retries available
			),
			expectedPass: false,
		},
		"success job with recent health": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5),    // seconds
				StaleTimeout:  ptr(3600), // 1 hour in seconds
				MaxRetries:    ptr(3),
			},
			job: createJobWithState(
				common.BuildRunRuntimeSuccess,
				now.Add(-30*time.Minute), // Within stale timeout
				0,
			),
			expectedPass: false,
		},
		"running job exactly at stale timeout boundary": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5),    // seconds
				StaleTimeout:  ptr(3600), // 1 hour in seconds
				MaxRetries:    ptr(3),
			},
			job: createJobWithState(
				common.BuildRunRuntimeRunning,
				now.Add(-1*time.Hour), // Exactly at boundary
				0,
			),
			expectedPass: true, // time.Since() includes execution time, so actually > boundary
		},
		"running job just past stale timeout boundary": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5),    // seconds
				StaleTimeout:  ptr(3600), // 1 hour in seconds
				MaxRetries:    ptr(3),
			},
			job: createJobWithState(
				common.BuildRunRuntimeRunning,
				now.Add(-1*time.Hour).Add(-1*time.Millisecond), // Just past
				0,
			),
			expectedPass: true,
		},
		"job at max retries exactly at health timeout boundary": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5),    // seconds
				StaleTimeout:  ptr(3600), // 1 hour in seconds
				MaxRetries:    ptr(3),
			},
			job: createJobWithState(
				common.BuildRunRuntimeRunning,
				now.Add(-5*time.Second), // Exactly at boundary
				3,
			),
			expectedPass: true, // time.Since() includes execution time, so actually > boundary
		},
		"job at max retries just past health timeout boundary": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5),    // seconds
				StaleTimeout:  ptr(3600), // 1 hour in seconds
				MaxRetries:    ptr(3),
			},
			job: createJobWithState(
				common.BuildRunRuntimeRunning,
				now.Add(-5*time.Second).Add(-1*time.Millisecond),
				3,
			),
			expectedPass: true,
		},
		"pending job with zero retries and recent health": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5),    // seconds
				StaleTimeout:  ptr(3600), // 1 hour in seconds
				MaxRetries:    ptr(0),
			},
			job: createJobWithState(
				common.BuildRunStatePending,
				now.Add(-2*time.Second),
				0,
			),
			expectedPass: false,
		},
		"pending job at zero max retries with stale health": {
			config: &common.StoreConfig{
				HealthTimeout: ptr(5),    // seconds
				StaleTimeout:  ptr(3600), // 1 hour in seconds
				MaxRetries:    ptr(0),
			},
			job: createJobWithState(
				common.BuildRunStatePending,
				now.Add(-10*time.Second),
				0,
			),
			expectedPass: false, // MaxRetries=0 defaults to 10, so 0 < 10 (not over limit)
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			logger := logrus.New()
			filter := newCanDeleteJobFilter(tt.config, logger)
			result := filter(tt.job)
			assert.Equal(t, tt.expectedPass, result)
		})
	}
}

func TestCanResumeAndCanDeleteFilters_Mutually_Exclusive(t *testing.T) {
	// Test that for typical job states, a job should either be resumable OR deletable, not both
	now := time.Now()
	config := &common.StoreConfig{
		HealthTimeout: ptr(5),    // seconds
		StaleTimeout:  ptr(3600), // 1 hour in seconds
		MaxRetries:    ptr(3),
	}

	logger := logrus.New()
	resumeFilter := newCanResumeJobFilter(config, logger)
	deleteFilter := newCanDeleteJobFilter(config, logger)

	tests := map[string]struct {
		job            *common.Job
		expectResume   bool
		expectDelete   bool
		allowBothFalse bool
		allowBothTrue  bool
		description    string
	}{
		"fresh running job": {
			job: createJobWithState(
				common.BuildRunRuntimeRunning,
				now.Add(-2*time.Second),
				0,
			),
			expectResume:   false,
			expectDelete:   false,
			allowBothFalse: true, // Job is fresh, not eligible for either
			description:    "Fresh running job should not be resumed or deleted",
		},
		"stale running job with retries": {
			job: createJobWithState(
				common.BuildRunRuntimeRunning,
				now.Add(-10*time.Second),
				1,
			),
			expectResume: true,
			expectDelete: false,
			description:  "Stale running job with retries should be resumable",
		},
		"stale running job at max retries": {
			job: createJobWithState(
				common.BuildRunRuntimeRunning,
				now.Add(-10*time.Second),
				3,
			),
			expectResume: false,
			expectDelete: true,
			description:  "Job at max retries should be deleted, not resumed",
		},
		"failed job": {
			job: createJobWithState(
				common.BuildRunRuntimeFailed,
				now.Add(-10*time.Second),
				0,
			),
			expectResume: false,
			expectDelete: true,
			description:  "Failed job should be deleted, not resumed",
		},
		"very stale running job": {
			job: createJobWithState(
				common.BuildRunRuntimeRunning,
				now.Add(-2*time.Hour),
				0,
			),
			expectResume:  true, // Stale health, has retries
			expectDelete:  true, // Exceeds stale timeout
			allowBothTrue: true, // This is an edge case where both apply
			description:   "Very stale job triggers both filters",
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			canResume := resumeFilter(tt.job)
			canDelete := deleteFilter(tt.job)

			switch {
			case tt.allowBothTrue:
				// Some edge cases allow both to be true
				assert.Equal(t, tt.expectResume, canResume, tt.description)
				assert.Equal(t, tt.expectDelete, canDelete, tt.description)
			case tt.allowBothFalse:
				// Some cases (fresh jobs) are neither resumable nor deletable
				assert.Equal(t, tt.expectResume, canResume, tt.description)
				assert.Equal(t, tt.expectDelete, canDelete, tt.description)
			default:
				// For most cases, should be mutually exclusive
				assert.Equal(t, tt.expectResume, canResume, tt.description)
				assert.Equal(t, tt.expectDelete, canDelete, tt.description)
				assert.NotEqual(t, canResume, canDelete, "Should be mutually exclusive for "+name)
			}
		})
	}
}

// Helper functions

func createJobWithState(buildState common.BuildRuntimeState, healthCheckAt time.Time, retries int) *common.Job {
	job := common.NewJob(&common.JobResponse{
		ID:    123,
		Token: "test-token",
		JobInfo: common.JobInfo{
			Name:  "test-job",
			Stage: "test",
		},
		GitInfo: common.GitInfo{
			RepoURL: "https://example.com/repo.git",
			Ref:     "refs/heads/main",
		},
	})

	job.State.SetBuildState(buildState)

	// Set health check time by creating an encoded state and decoding it
	encoded := &common.EncodedJobRuntimeState{
		Retries:       retries,
		BuildState:    buildState,
		Stage:         common.BuildStageGetSources,
		HealthCheckAt: healthCheckAt,
		StartedAt:     healthCheckAt,
		SentTrace:     0,
	}
	decodedState, _ := encoded.FromEncoded()
	job.State = decodedState

	return job
}

func ptr[T any](v T) *T {
	return &v
}
