//go:build !integration

package common

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gitlab.com/gitlab-org/gitlab-runner/testutil"
)

func TestCanResumeJobFilter(t *testing.T) {
	type jobState struct {
		buildState  BuildRuntimeState
		healthCheck time.Time
		retries     int
	}

	tests := map[string]struct {
		cfg                  *StoreConfig
		jobState             jobState
		expectedFilterResult bool
	}{
		"Job is running": {
			cfg: &StoreConfig{
				HealthTimeout: testutil.Ptr(DurationOrSeconds(time.Second)),
				MaxRetries:    testutil.Ptr(3),
			},
			jobState: jobState{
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
			jobState: jobState{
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
			jobState: jobState{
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
			jobState: jobState{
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
			jobState: jobState{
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
			jobState: jobState{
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
			jobState: jobState{
				buildState:  BuildRunRuntimeRunning,
				healthCheck: time.Now().Add(-2 * time.Minute),
				retries:     1,
			},
			expectedFilterResult: false,
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			job := NewJob(nil)
			job.State.SetBuildState(tt.jobState.buildState)
			job.State.HealthCheckAt = tt.jobState.healthCheck
			job.State.Retries = tt.jobState.retries

			result := canResumeJobFilter{cfg: tt.cfg}.Do(job)

			require.Equal(t, tt.expectedFilterResult, result)
		})
	}
}

func TestCanDeleteJobFilter(t *testing.T) {
	type jobState struct {
		buildState  BuildRuntimeState
		healthCheck time.Time
	}

	tests := map[string]struct {
		cfg                  *StoreConfig
		jobState             jobState
		expectedFilterResult bool
	}{
		"Job is running not stale yet": {
			cfg: &StoreConfig{
				StaleTimeout: testutil.Ptr(DurationOrSeconds(time.Minute)),
			},
			jobState: jobState{
				buildState:  BuildRunRuntimeRunning,
				healthCheck: time.Now().Add(-time.Second),
			},
			expectedFilterResult: false,
		},
		"Job is running but is stale": {
			cfg: &StoreConfig{
				StaleTimeout: testutil.Ptr(DurationOrSeconds(time.Second)),
			},
			jobState: jobState{
				buildState:  BuildRunRuntimeRunning,
				healthCheck: time.Now().Add(-time.Minute),
			},
			expectedFilterResult: true,
		},
		"Job is failed and not stale": {
			cfg: &StoreConfig{
				StaleTimeout: testutil.Ptr(DurationOrSeconds(time.Minute)),
			},
			jobState: jobState{
				buildState:  BuildRunRuntimeFailed,
				healthCheck: time.Now().Add(-time.Second),
			},
			expectedFilterResult: true,
		},
		"Job is pending not stale": {
			cfg: &StoreConfig{
				StaleTimeout: testutil.Ptr(DurationOrSeconds(time.Minute)),
			},
			jobState: jobState{
				buildState:  BuildRunRuntimePending,
				healthCheck: time.Now().Add(-time.Second),
			},
			expectedFilterResult: false,
		},
		"Job is pending and stale": {
			cfg: &StoreConfig{
				StaleTimeout: testutil.Ptr(DurationOrSeconds(time.Second)),
			},
			jobState: jobState{
				buildState:  BuildRunRuntimePending,
				healthCheck: time.Now().Add(-time.Minute),
			},
			expectedFilterResult: true,
		},
		"Job is cancelled": {
			cfg: &StoreConfig{
				StaleTimeout: testutil.Ptr(DurationOrSeconds(time.Second)),
			},
			jobState: jobState{
				buildState:  BuildRunRuntimeCanceled,
				healthCheck: time.Now().Add(-time.Minute),
			},
			expectedFilterResult: true,
		},
		"Job is terminated": {
			cfg: &StoreConfig{
				StaleTimeout: testutil.Ptr(DurationOrSeconds(time.Second)),
			},
			jobState: jobState{
				buildState:  BuildRunRuntimeTerminated,
				healthCheck: time.Now().Add(-time.Minute),
			},
			expectedFilterResult: true,
		},
		"Job is time out": {
			cfg: &StoreConfig{
				StaleTimeout: testutil.Ptr(DurationOrSeconds(time.Second)),
			},
			jobState: jobState{
				buildState:  BuildRunRuntimeTimedout,
				healthCheck: time.Now().Add(-time.Minute),
			},
			expectedFilterResult: true,
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			job := NewJob(nil)
			job.State.SetBuildState(tt.jobState.buildState)
			job.State.HealthCheckAt = tt.jobState.healthCheck

			result := canDeleteJobFilter{cfg: tt.cfg}.Do(job)

			require.Equal(t, tt.expectedFilterResult, result)
		})
	}
}
