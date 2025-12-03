//go:build !integration

package common

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestJob(t *testing.T) {
	response, err := GetSuccessfulBuild()
	require.NoError(t, err)

	job := NewJob(&response)
	require.NotNil(t, job)
	assert.Equal(t, response, *job.JobResponse)
	assert.NotNil(t, job.State)
}

func TestStatefulJobManager_RequestJob_Store_Empty(t *testing.T) {
	response, err := GetSuccessfulBuild()
	require.NoError(t, err)

	store := NewMockJobStore(t)
	store.On("Request").Return(nil, nil).Once()
	store.On("Update", mock.AnythingOfType("*common.Job")).Return(nil).Once()
	store.On("Get", response.ID).Return(NewJob(&response), nil).Once()

	nw := NewMockNetwork(t)
	nw.On("RequestJob", mock.Anything, mock.Anything, mock.Anything).Return(&response, true).Once()

	manager := NewDefaultJobManager(
		nw,
		store,
	)

	config := RunnerConfig{}
	newJobResponse, healthy := manager.RequestJob(t.Context(), config, nil)
	require.True(t, healthy)
	require.Equal(t, response, *newJobResponse)

	// Verify job was stored in store
	job, err := store.Get(response.ID)
	require.NoError(t, err)
	require.NotNil(t, job)
	require.NotNil(t, job.State)
}

func TestStatefulJobManager_RequestJob_Store(t *testing.T) {
	response, err := GetSuccessfulBuild()
	require.NoError(t, err)

	job := NewJob(&response)
	// simulate job being restored
	job.State.SetStage(BuildStageResolveSecrets)

	store := NewMockJobStore(t)
	store.On("Request").Return(job, nil).Once()
	store.On("Update", job).Return(nil).Once()
	store.On("Get", response.ID).Return(job, nil).Once()

	manager := NewDefaultJobManager(
		nil,
		store,
	)

	config := RunnerConfig{}
	newJobResponse, healthy := manager.RequestJob(t.Context(), config, nil)
	// wait for the update goroutine to start
	time.Sleep(100 * time.Millisecond)
	require.True(t, healthy)
	require.Equal(t, response, *newJobResponse)

	// Get job from storage to check state
	newJob, err := store.Get(response.ID)
	require.NoError(t, err)
	require.NotNil(t, newJob)
	require.NotNil(t, newJob.State)
	require.True(t, newJob.State.IsResumed())
}

func TestStatefulJobManager_RequestJob_Store_Error_Should_Call_Network(t *testing.T) {
	response, err := GetSuccessfulBuild()
	require.NoError(t, err)

	store := NewMockJobStore(t)
	store.On("Request").Return(nil, errors.New("err")).Once()
	store.On("Update", mock.AnythingOfType("*common.Job")).Return(nil).Once()
	store.On("Get", response.ID).Return(NewJob(&response), nil).Once()

	nw := NewMockNetwork(t)
	nw.On("RequestJob", mock.Anything, mock.Anything, mock.Anything).Return(&response, true).Once()

	manager := NewDefaultJobManager(
		nw,
		store,
	)

	config := RunnerConfig{}
	newJobResponse, healthy := manager.RequestJob(t.Context(), config, nil)
	require.True(t, healthy)
	require.Equal(t, response, *newJobResponse)

	// Verify job was stored in store
	job, err := store.Get(response.ID)
	require.NoError(t, err)
	require.NotNil(t, job)
	require.NotNil(t, job.State)
}

func TestStatefulJobManager_ProcessJob_Not_Resumed(t *testing.T) {
	response, err := GetSuccessfulBuild()
	require.NoError(t, err)

	cfg := RunnerConfig{}

	job := NewJob(&response)
	job.State.SetSentTrace(11)
	// Record initial health check time before any processing
	initialHealthCheck := job.State.GetHealthCheckAt()

	store := NewMockJobStore(t)
	store.On("Update", job).Return(nil)
	store.On("Get", job.ID).Return(job, nil)

	trace := NewMockJobTrace(t)
	ch := make(chan struct{})
	trace.On("SetPatchFunc", mock.AnythingOfType("common.JobTracePatchFunc")).Return()
	trace.On("SetUpdateJobFunc", mock.AnythingOfType("common.JobTraceUpdateJobFunc")).Return()
	trace.On("SetOffset", mock.AnythingOfType("int64")).Return(nil)
	trace.On("Done").
		Run(func(mock.Arguments) {
			time.AfterFunc(time.Second*2, func() {
				close(ch)
			})
		}).
		Return((<-chan struct{})(ch)).
		Once()

	trace.On("Done").Return((<-chan struct{})(ch))

	nw := NewMockNetwork(t)
	nw.On("ProcessJob", cfg, mock.MatchedBy(func(creds *JobCredentials) bool {
		return creds.ID == job.ID
	})).Return(trace, nil).Once()

	manager := NewDefaultJobManager(
		nw,
		store,
	)

	// Job is accessible via store mock

	// Sleep a bit to ensure time difference on all platforms
	time.Sleep(10 * time.Millisecond)

	credentials := &JobCredentials{ID: job.ID}
	newTrace, err := manager.ProcessJob(cfg, credentials)
	time.Sleep(2 * time.Second)
	require.NoError(t, err)
	assert.Equal(t, newTrace, trace)
	
	// Verify health check was updated
	finalHealthCheck := job.State.GetHealthCheckAt()
	assert.True(t, finalHealthCheck.After(initialHealthCheck), 
		"Health check should be updated after processing, initial: %v, final: %v", 
		initialHealthCheck, finalHealthCheck)
}

func TestStatefulJobManager_ProcessJob_Resumed(t *testing.T) {
	response, err := GetSuccessfulBuild()
	require.NoError(t, err)

	cfg := RunnerConfig{}

	job := NewJob(&response)
	job.State.SetSentTrace(11)
	job.State.SetBuildState(BuildRunRuntimeRunning)
	job.State.SetStage(BuildStageResolveSecrets)
	// Record initial health check time before any processing
	initialHealthCheck := job.State.GetHealthCheckAt()
	job.State.Resume()

	store := NewMockJobStore(t)
	store.On("Update", job).Return(nil)
	store.On("Get", job.ID).Return(job, nil)

	trace := NewMockJobTrace(t)
	// Disable has to be called as well when a Job is considered resumed
	trace.On("Disable").Once()
	trace.On("SetPatchFunc", mock.AnythingOfType("common.JobTracePatchFunc")).Return()
	trace.On("SetUpdateJobFunc", mock.AnythingOfType("common.JobTraceUpdateJobFunc")).Return()
	trace.On("SetOffset", mock.AnythingOfType("int64")).Return(nil)
	ch := make(chan struct{})
	trace.On("Done").
		Run(func(mock.Arguments) {
			time.AfterFunc(time.Second*2, func() {
				close(ch)
			})
		}).
		Return((<-chan struct{})(ch)).
		Once()

	trace.On("Done").Return((<-chan struct{})(ch))

	nw := NewMockNetwork(t)
	nw.On("ProcessJob", cfg, mock.MatchedBy(func(creds *JobCredentials) bool {
		return creds.ID == job.ID
	})).Return(trace, nil).Once()

	manager := NewDefaultJobManager(
		nw,
		store,
	)

	// Job is accessible via store mock

	// Sleep a bit to ensure time difference on all platforms
	time.Sleep(10 * time.Millisecond)

	credentials := &JobCredentials{ID: job.ID}
	newTrace, err := manager.ProcessJob(cfg, credentials)
	time.Sleep(2 * time.Second)
	require.NoError(t, err)
	assert.Equal(t, newTrace, trace)
	
	// Verify health check was updated
	finalHealthCheck := job.State.GetHealthCheckAt()
	assert.True(t, finalHealthCheck.After(initialHealthCheck), 
		"Health check should be updated after processing, initial: %v, final: %v", 
		initialHealthCheck, finalHealthCheck)
}

// TestStatefulJobManager_RequestJobState removed - RequestJobState method no longer exists

func TestDefaultJobManager_UpdateJob(t *testing.T) {
	response, err := GetSuccessfulBuild()
	require.NoError(t, err)

	tests := map[string]struct {
		setupMocks      func(*MockJobStore, *MockNetwork)
		jobInfo         UpdateJobInfo
		expectedResult  UpdateJobResult
		shouldRemoveJob bool
	}{
		"successful job completion removes from store": {
			setupMocks: func(store *MockJobStore, nw *MockNetwork) {
				job := NewJob(&response)
				store.On("Get", response.ID).Return(job, nil).Once()
				store.On("Remove", job).Return(nil).Once()
				nw.On("UpdateJob", mock.Anything, mock.Anything, mock.Anything).
					Return(UpdateJobResult{State: UpdateSucceeded}).Once()
			},
			jobInfo: UpdateJobInfo{
				State: Success,
			},
			expectedResult: UpdateJobResult{
				State: UpdateSucceeded,
			},
			shouldRemoveJob: true,
		},
		"failed job removes from store": {
			setupMocks: func(store *MockJobStore, nw *MockNetwork) {
				job := NewJob(&response)
				store.On("Get", response.ID).Return(job, nil).Once()
				store.On("Remove", job).Return(nil).Once()
				nw.On("UpdateJob", mock.Anything, mock.Anything, mock.Anything).
					Return(UpdateJobResult{State: UpdateSucceeded}).Once()
			},
			jobInfo: UpdateJobInfo{
				State: Failed,
			},
			expectedResult: UpdateJobResult{
				State: UpdateSucceeded,
			},
			shouldRemoveJob: true,
		},
		"running job does not remove from store": {
			setupMocks: func(store *MockJobStore, nw *MockNetwork) {
				job := NewJob(&response)
				store.On("Get", response.ID).Return(job, nil).Once()
				nw.On("UpdateJob", mock.Anything, mock.Anything, mock.Anything).
					Return(UpdateJobResult{State: UpdateSucceeded}).Once()
			},
			jobInfo: UpdateJobInfo{
				State: Running,
			},
			expectedResult: UpdateJobResult{
				State: UpdateSucceeded,
			},
			shouldRemoveJob: false,
		},
		"update failed returns failed state": {
			setupMocks: func(store *MockJobStore, nw *MockNetwork) {
				job := NewJob(&response)
				store.On("Get", response.ID).Return(job, nil).Once()
				nw.On("UpdateJob", mock.Anything, mock.Anything, mock.Anything).
					Return(UpdateJobResult{State: UpdateFailed}).Once()
			},
			jobInfo: UpdateJobInfo{
				State: Success,
			},
			expectedResult: UpdateJobResult{
				State: UpdateFailed,
			},
			shouldRemoveJob: false,
		},
		"job not found in store returns failed": {
			setupMocks: func(store *MockJobStore, nw *MockNetwork) {
				store.On("Get", response.ID).Return(nil, errors.New("not found")).Once()
			},
			jobInfo: UpdateJobInfo{
				State: Success,
			},
			expectedResult: UpdateJobResult{
				State: UpdateFailed,
			},
			shouldRemoveJob: false,
		},
		"nil job in store returns failed": {
			setupMocks: func(store *MockJobStore, nw *MockNetwork) {
				store.On("Get", response.ID).Return(nil, nil).Once()
			},
			jobInfo: UpdateJobInfo{
				State: Success,
			},
			expectedResult: UpdateJobResult{
				State: UpdateFailed,
			},
			shouldRemoveJob: false,
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			store := NewMockJobStore(t)
			nw := NewMockNetwork(t)
			tt.setupMocks(store, nw)

			manager := NewDefaultJobManager(nw, store)
			credentials := &JobCredentials{ID: response.ID}
			result := manager.UpdateJob(RunnerConfig{}, credentials, tt.jobInfo)

			assert.Equal(t, tt.expectedResult.State, result.State)
		})
	}
}

func TestDefaultJobManager_PatchTrace(t *testing.T) {
	response, err := GetSuccessfulBuild()
	require.NoError(t, err)

	content := []byte("trace content")
	startOffset := 0

	tests := map[string]struct {
		setupMocks     func(*MockJobStore, *MockNetwork)
		expectedResult PatchTraceResult
		updateType     JobStoreUpdateType
	}{
		"successful patch updates trace offset": {
			setupMocks: func(store *MockJobStore, nw *MockNetwork) {
				job := NewJob(&response)
				store.On("Get", response.ID).Return(job, nil).Once()
				store.On("Update", job).Return(nil).Once()
				nw.On("PatchTrace", mock.Anything, mock.Anything, content, startOffset, false).
					Return(PatchTraceResult{State: PatchSucceeded, SentOffset: 100}).Once()
			},
			expectedResult: PatchTraceResult{
				State:      PatchSucceeded,
				SentOffset: 100,
			},
			updateType: JobStoreUpdateTrace,
		},
		"range mismatch updates trace offset": {
			setupMocks: func(store *MockJobStore, nw *MockNetwork) {
				job := NewJob(&response)
				store.On("Get", response.ID).Return(job, nil).Once()
				store.On("Update", job).Return(nil).Once()
				nw.On("PatchTrace", mock.Anything, mock.Anything, content, startOffset, false).
					Return(PatchTraceResult{State: PatchRangeMismatch, SentOffset: 50}).Once()
			},
			expectedResult: PatchTraceResult{
				State:      PatchRangeMismatch,
				SentOffset: 50,
			},
			updateType: JobStoreUpdateTrace,
		},
		"failed patch updates health only": {
			setupMocks: func(store *MockJobStore, nw *MockNetwork) {
				job := NewJob(&response)
				store.On("Get", response.ID).Return(job, nil).Once()
				store.On("Update", job).Return(nil).Once()
				nw.On("PatchTrace", mock.Anything, mock.Anything, content, startOffset, false).
					Return(PatchTraceResult{State: PatchFailed}).Once()
			},
			expectedResult: PatchTraceResult{
				State: PatchFailed,
			},
			updateType: JobStoreUpdateHealth,
		},
		"abort patch updates health only": {
			setupMocks: func(store *MockJobStore, nw *MockNetwork) {
				job := NewJob(&response)
				store.On("Get", response.ID).Return(job, nil).Once()
				store.On("Update", job).Return(nil).Once()
				nw.On("PatchTrace", mock.Anything, mock.Anything, content, startOffset, false).
					Return(PatchTraceResult{State: PatchAbort}).Once()
			},
			expectedResult: PatchTraceResult{
				State: PatchAbort,
			},
			updateType: JobStoreUpdateHealth,
		},
		"job not found in store returns failed": {
			setupMocks: func(store *MockJobStore, nw *MockNetwork) {
				store.On("Get", response.ID).Return(nil, errors.New("not found")).Once()
			},
			expectedResult: PatchTraceResult{
				State: PatchFailed,
			},
		},
		"nil job in store returns failed": {
			setupMocks: func(store *MockJobStore, nw *MockNetwork) {
				store.On("Get", response.ID).Return(nil, nil).Once()
			},
			expectedResult: PatchTraceResult{
				State: PatchFailed,
			},
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			store := NewMockJobStore(t)
			nw := NewMockNetwork(t)
			tt.setupMocks(store, nw)

			manager := NewDefaultJobManager(nw, store)
			credentials := &JobCredentials{ID: response.ID}
			result := manager.PatchTrace(RunnerConfig{}, credentials, content, startOffset, false)

			assert.Equal(t, tt.expectedResult.State, result.State)
			if result.State == PatchSucceeded || result.State == PatchRangeMismatch {
				assert.Equal(t, tt.expectedResult.SentOffset, result.SentOffset)
			}
		})
	}
}

func TestJob_EncodingDecoding(t *testing.T) {
	response, err := GetSuccessfulBuild()
	require.NoError(t, err)

	tests := map[string]struct {
		setupJob    func(*Job)
		validateJob func(*testing.T, *Job)
	}{
		"fresh job encodes and decodes correctly": {
			setupJob: func(j *Job) {
				// Job is fresh, no modifications
			},
			validateJob: func(t *testing.T, j *Job) {
				assert.Equal(t, response.ID, j.ID)
				assert.NotNil(t, j.State)
				assert.False(t, j.State.IsResumed())
				assert.Equal(t, BuildStage(""), j.State.GetStage())
				assert.Equal(t, int64(0), j.State.GetSentTrace())
			},
		},
		"job with state encodes and decodes correctly": {
			setupJob: func(j *Job) {
				j.State.SetStage(BuildStageResolveSecrets)
				j.State.SetBuildState(BuildRunRuntimeRunning)
				j.State.SetSentTrace(100)
				// Note: Resume() state is not persisted in encoding
			},
			validateJob: func(t *testing.T, j *Job) {
				assert.Equal(t, response.ID, j.ID)
				assert.NotNil(t, j.State)
				// Note: resumed state is not persisted, so it will be false after decode
				assert.False(t, j.State.IsResumed())
				assert.Equal(t, BuildStageResolveSecrets, j.State.GetStage())
				assert.Equal(t, BuildRunRuntimeRunning, j.State.GetBuildState())
				assert.Equal(t, int64(100), j.State.GetSentTrace())
			},
		},
		"job with multiple state fields encodes and decodes correctly": {
			setupJob: func(j *Job) {
				j.State.SetStage(BuildStageAfterScript)
				j.State.SetBuildState(BuildRunRuntimeRunning)
				j.State.SetSentTrace(250)
			},
			validateJob: func(t *testing.T, j *Job) {
				assert.Equal(t, BuildStageAfterScript, j.State.GetStage())
				assert.Equal(t, BuildRunRuntimeRunning, j.State.GetBuildState())
				assert.Equal(t, int64(250), j.State.GetSentTrace())
			},
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			// Create job
			job := NewJob(&response)
			tt.setupJob(job)

			// Encode
			encoded, err := job.ToEncoded()
			require.NoError(t, err)
			require.NotNil(t, encoded)
			assert.Equal(t, response.ID, encoded.JobResponse.ID)

			// Decode
			decoded, err := encoded.FromEncoded()
			require.NoError(t, err)
			require.NotNil(t, decoded)

			// Validate
			tt.validateJob(t, decoded)
		})
	}
}

func TestEncodedJob_FromEncoded_NilHandling(t *testing.T) {
	tests := map[string]struct {
		encodedJob *EncodedJob
		expectNil  bool
	}{
		"nil encoded job returns nil": {
			encodedJob: nil,
			expectNil:  true,
		},
		"encoded job with nil response returns nil": {
			encodedJob: &EncodedJob{
				JobResponse: nil,
			},
			expectNil: true,
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			decoded, err := tt.encodedJob.FromEncoded()
			require.NoError(t, err)
			if tt.expectNil {
				assert.Nil(t, decoded)
			} else {
				assert.NotNil(t, decoded)
			}
		})
	}
}

func TestUpdateJobStore(t *testing.T) {
	response, err := GetSuccessfulBuild()
	require.NoError(t, err)

	tests := map[string]struct {
		update      JobStoreUpdate
		setupMocks  func(*MockJobStore, *Job)
		validateJob func(*testing.T, *Job)
	}{
		"health update updates timestamp": {
			update: JobStoreUpdate{ev: JobStoreUpdateHealth},
			setupMocks: func(store *MockJobStore, job *Job) {
				store.On("Update", job).Return(nil).Once()
			},
			validateJob: func(t *testing.T, job *Job) {
				assert.NotZero(t, job.State.GetHealthCheckAt())
			},
		},
		"trace update sets sent trace": {
			update: JobStoreUpdate{ev: JobStoreUpdateTrace, sentTrace: 200},
			setupMocks: func(store *MockJobStore, job *Job) {
				store.On("Update", job).Return(nil).Once()
			},
			validateJob: func(t *testing.T, job *Job) {
				assert.Equal(t, int64(200), job.State.GetSentTrace())
				assert.NotZero(t, job.State.GetHealthCheckAt())
			},
		},
		"resume update marks job as resumed": {
			update: JobStoreUpdate{ev: JobStoreUpdateResume},
			setupMocks: func(store *MockJobStore, job *Job) {
				job.State.SetStage(BuildStageGetSources)
				store.On("Update", job).Return(nil).Once()
			},
			validateJob: func(t *testing.T, job *Job) {
				assert.True(t, job.State.IsResumed())
				assert.Equal(t, BuildStageGetSources, job.State.GetResumedFromStage())
				assert.NotZero(t, job.State.GetHealthCheckAt())
			},
		},
		"remove update calls store remove": {
			update: JobStoreUpdate{ev: JobStoreUpdateRemove},
			setupMocks: func(store *MockJobStore, job *Job) {
				store.On("Remove", job).Return(nil).Once()
			},
			validateJob: func(t *testing.T, job *Job) {
				// No state changes expected for remove
			},
		},
		"update with store error logs error": {
			update: JobStoreUpdate{ev: JobStoreUpdateHealth},
			setupMocks: func(store *MockJobStore, job *Job) {
				store.On("Update", job).Return(errors.New("store error")).Once()
			},
			validateJob: func(t *testing.T, job *Job) {
				// Health check should still be updated even if store fails
				assert.NotZero(t, job.State.GetHealthCheckAt())
			},
		},
		"remove with store error logs error": {
			update: JobStoreUpdate{ev: JobStoreUpdateRemove},
			setupMocks: func(store *MockJobStore, job *Job) {
				store.On("Remove", job).Return(errors.New("remove error")).Once()
			},
			validateJob: func(t *testing.T, job *Job) {
				// No state changes expected
			},
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			store := NewMockJobStore(t)
			job := NewJob(&response)
			tt.setupMocks(store, job)

			config := RunnerConfig{}
			updateJobStore(store, job, config, tt.update)

			tt.validateJob(t, job)
		})
	}
}

func TestUpdateJobHealth(t *testing.T) {
	response, err := GetSuccessfulBuild()
	require.NoError(t, err)

	tests := map[string]struct {
		healthInterval time.Duration
		runDuration    time.Duration
		minUpdates     int
		maxUpdates     int
	}{
		"updates job health periodically": {
			healthInterval: 50 * time.Millisecond,
			runDuration:    200 * time.Millisecond,
			minUpdates:     3, // Should get at least 3 updates (immediate + 3 ticks)
			maxUpdates:     6, // Allow some variance
		},
		"stops when done channel closes": {
			healthInterval: 10 * time.Millisecond,
			runDuration:    100 * time.Millisecond,
			minUpdates:     1,  // At least the immediate update
			maxUpdates:     15, // Should stop after done closes
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			store := NewMockJobStore(t)
			job := NewJob(&response)
			config := RunnerConfig{}

			var updateCount int32
			store.On("Update", job).Run(func(args mock.Arguments) {
				atomic.AddInt32(&updateCount, 1)
			}).Return(nil)

			done := make(chan struct{})

			// Start the health update goroutine
			go updateJobHealth(store, job, config, tt.healthInterval, done)

			// Let it run for specified duration
			time.Sleep(tt.runDuration)

			// Close done channel to stop the goroutine
			close(done)

			// Give it a moment to stop
			time.Sleep(50 * time.Millisecond)

			finalCount := int(atomic.LoadInt32(&updateCount))
			assert.GreaterOrEqual(t, finalCount, tt.minUpdates,
				"Expected at least %d updates, got %d", tt.minUpdates, finalCount)
			assert.LessOrEqual(t, finalCount, tt.maxUpdates,
				"Expected at most %d updates, got %d", tt.maxUpdates, finalCount)
		})
	}
}
