//go:build !integration

package common

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gitlab.com/gitlab-org/gitlab-runner/testutil"
)

type testJobState struct {
	buildState  BuildRuntimeState
	healthCheck time.Time
	retries     int
}

func (t testJobState) Job() *Job {
	job := NewJob(nil)
	job.State.SetBuildState(t.buildState)
	job.State.HealthCheckAt = t.healthCheck
	job.State.Retries = t.retries

	return job
}

func TestCanResumeJobFilter(t *testing.T) {
	tests := map[string]struct {
		cfg                  *StoreConfig
		jobState             testJobState
		expectedFilterResult bool
	}{
		"Job is running": {
			cfg: &StoreConfig{
				HealthTimeout: testutil.Ptr(DurationOrSeconds(time.Second)),
				MaxRetries:    testutil.Ptr(3),
			},
			jobState: testJobState{
				buildState:  BuildRunRuntimeRunning,
				healthCheck: time.Now().Add(-time.Minute),
				retries:     1,
			},
			expectedFilterResult: true,
		},
		"Job is failed": {
			cfg: &StoreConfig{
				HealthTimeout: testutil.Ptr(DurationOrSeconds(time.Second)),
				MaxRetries:    testutil.Ptr(3),
			},
			jobState: testJobState{
				buildState:  BuildRunRuntimeFailed,
				healthCheck: time.Now().Add(-time.Minute),
				retries:     1,
			},
			expectedFilterResult: false,
		},
		"Job is pending": {
			cfg: &StoreConfig{
				HealthTimeout: testutil.Ptr(DurationOrSeconds(time.Second)),
				MaxRetries:    testutil.Ptr(3),
			},
			jobState: testJobState{
				buildState:  BuildRunRuntimePending,
				healthCheck: time.Now().Add(-time.Minute),
				retries:     1,
			},
			expectedFilterResult: true,
		},
		"Job health check timeout and has retries": {
			cfg: &StoreConfig{
				HealthTimeout: testutil.Ptr(DurationOrSeconds(5 * time.Minute)),
				MaxRetries:    testutil.Ptr(3),
			},
			jobState: testJobState{
				buildState:  BuildRunRuntimeRunning,
				healthCheck: time.Now().Add(-10 * time.Minute),
				retries:     2,
			},
			expectedFilterResult: true,
		},
		"Job health check timeout and has no retries": {
			cfg: &StoreConfig{
				HealthTimeout: testutil.Ptr(DurationOrSeconds(5 * time.Minute)),
				MaxRetries:    testutil.Ptr(3),
			},
			jobState: testJobState{
				buildState:  BuildRunRuntimeRunning,
				healthCheck: time.Now().Add(-10 * time.Minute),
				retries:     3,
			},
			expectedFilterResult: false,
		},
		"Job retries greater than max retries": {
			cfg: &StoreConfig{
				HealthTimeout: testutil.Ptr(DurationOrSeconds(5 * time.Minute)),
				MaxRetries:    testutil.Ptr(3),
			},
			jobState: testJobState{
				buildState:  BuildRunRuntimeRunning,
				healthCheck: time.Now().Add(-time.Minute),
				retries:     4,
			},
			expectedFilterResult: false,
		},
		"Job health check within timeout": {
			cfg: &StoreConfig{
				HealthTimeout: testutil.Ptr(DurationOrSeconds(5 * time.Minute)),
				MaxRetries:    testutil.Ptr(3),
			},
			jobState: testJobState{
				buildState:  BuildRunRuntimeRunning,
				healthCheck: time.Now().Add(-2 * time.Minute),
				retries:     1,
			},
			expectedFilterResult: false,
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			require.Equal(t, tt.expectedFilterResult, canResumeJobFilter{cfg: tt.cfg}.Do(tt.jobState.Job()))
		})
	}
}

func TestCanDeleteJobFilter(t *testing.T) {
	tests := map[string]struct {
		cfg                  *StoreConfig
		jobState             testJobState
		expectedFilterResult bool
	}{
		"Job is running not stale yet": {
			cfg: &StoreConfig{
				StaleTimeout: testutil.Ptr(DurationOrSeconds(time.Minute)),
			},
			jobState: testJobState{
				buildState:  BuildRunRuntimeRunning,
				healthCheck: time.Now().Add(-time.Second),
			},
			expectedFilterResult: false,
		},
		"Job is running but is stale": {
			cfg: &StoreConfig{
				StaleTimeout: testutil.Ptr(DurationOrSeconds(time.Second)),
			},
			jobState: testJobState{
				buildState:  BuildRunRuntimeRunning,
				healthCheck: time.Now().Add(-time.Minute),
			},
			expectedFilterResult: true,
		},
		"Job is failed and not stale": {
			cfg: &StoreConfig{
				StaleTimeout: testutil.Ptr(DurationOrSeconds(time.Minute)),
			},
			jobState: testJobState{
				buildState:  BuildRunRuntimeFailed,
				healthCheck: time.Now().Add(-time.Second),
			},
			expectedFilterResult: true,
		},
		"Job is pending not stale": {
			cfg: &StoreConfig{
				StaleTimeout: testutil.Ptr(DurationOrSeconds(time.Minute)),
			},
			jobState: testJobState{
				buildState:  BuildRunRuntimePending,
				healthCheck: time.Now().Add(-time.Second),
			},
			expectedFilterResult: false,
		},
		"Job is pending and stale": {
			cfg: &StoreConfig{
				StaleTimeout: testutil.Ptr(DurationOrSeconds(time.Second)),
			},
			jobState: testJobState{
				buildState:  BuildRunRuntimePending,
				healthCheck: time.Now().Add(-time.Minute),
			},
			expectedFilterResult: true,
		},
		"Job is cancelled": {
			cfg: &StoreConfig{
				StaleTimeout: testutil.Ptr(DurationOrSeconds(time.Second)),
			},
			jobState: testJobState{
				buildState:  BuildRunRuntimeCanceled,
				healthCheck: time.Now().Add(-time.Minute),
			},
			expectedFilterResult: true,
		},
		"Job is terminated": {
			cfg: &StoreConfig{
				StaleTimeout: testutil.Ptr(DurationOrSeconds(time.Second)),
			},
			jobState: testJobState{
				buildState:  BuildRunRuntimeTerminated,
				healthCheck: time.Now().Add(-time.Minute),
			},
			expectedFilterResult: true,
		},
		"Job is timed out": {
			cfg: &StoreConfig{
				StaleTimeout: testutil.Ptr(DurationOrSeconds(time.Second)),
			},
			jobState: testJobState{
				buildState:  BuildRunRuntimeTimedout,
				healthCheck: time.Now().Add(-time.Minute),
			},
			expectedFilterResult: true,
		},
		"Job is running and over retry limit": {
			cfg: &StoreConfig{
				StaleTimeout:  testutil.Ptr(DurationOrSeconds(time.Minute)),
				HealthTimeout: testutil.Ptr(DurationOrSeconds(time.Minute)),
			},
			jobState: testJobState{
				buildState:  BuildRunRuntimeRunning,
				healthCheck: time.Now().Add(-time.Second),
			},
			expectedFilterResult: false,
		},
		"Job is unhealthy and over retry limit": {
			cfg: &StoreConfig{
				StaleTimeout:  testutil.Ptr(DurationOrSeconds(time.Hour)),
				HealthTimeout: testutil.Ptr(DurationOrSeconds(time.Second)),
				MaxRetries:    testutil.Ptr(3),
			},
			jobState: testJobState{
				buildState:  BuildRunRuntimeRunning,
				healthCheck: time.Now().Add(-time.Minute),
				retries:     4,
			},
			expectedFilterResult: true,
		},
		"Job is unhealthy and at retry limit": {
			cfg: &StoreConfig{
				StaleTimeout:  testutil.Ptr(DurationOrSeconds(time.Hour)),
				HealthTimeout: testutil.Ptr(DurationOrSeconds(time.Second)),
				MaxRetries:    testutil.Ptr(3),
			},
			jobState: testJobState{
				buildState:  BuildRunRuntimeRunning,
				healthCheck: time.Now().Add(-time.Minute),
				retries:     3,
			},
			expectedFilterResult: true,
		},
		"Job is unhealthy and below": {
			cfg: &StoreConfig{
				StaleTimeout:  testutil.Ptr(DurationOrSeconds(time.Hour)),
				HealthTimeout: testutil.Ptr(DurationOrSeconds(time.Second)),
				MaxRetries:    testutil.Ptr(3),
			},
			jobState: testJobState{
				buildState:  BuildRunRuntimeRunning,
				healthCheck: time.Now().Add(-time.Minute),
				retries:     2,
			},
			expectedFilterResult: false,
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			require.Equal(t, tt.expectedFilterResult, canDeleteJobFilter{cfg: tt.cfg}.Do(tt.jobState.Job()))
		})
	}
}
