//go:build !integration

package common

import (
	"context"
	"errors"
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
	store.On("Update", mock.MatchedBy(func(job *Job) bool {
		return job.ID == response.ID && job.State != nil
	})).Return(nil).Once()

	nw := NewMockNetwork(t)
	nw.On("RequestJob", mock.Anything, mock.Anything, mock.Anything).Return(&response, true).Once()

	manager := NewDefaultJobManager(
		nw,
		store,
	)

	config := RunnerConfig{}
	newJobResponse, healthy := manager.RequestJob(context.Background(), config, nil)
	require.True(t, healthy)
	require.Equal(t, response, *newJobResponse)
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

	manager := NewDefaultJobManager(
		nil,
		store,
	)

	config := RunnerConfig{}
	newJobResponse, healthy := manager.RequestJob(context.Background(), config, nil)
	// wait for the update goroutine to start
	time.Sleep(100 * time.Millisecond)
	require.True(t, healthy)
	require.Equal(t, response, *newJobResponse)
	require.True(t, job.State.IsResumed())
}

func TestStatefulJobManager_RequestJob_Store_Error_Should_Call_Network(t *testing.T) {
	response, err := GetSuccessfulBuild()
	require.NoError(t, err)

	store := NewMockJobStore(t)
	store.On("Request").Return(nil, errors.New("err")).Once()
	store.On("Update", mock.MatchedBy(func(job *Job) bool {
		return job.ID == response.ID && job.State != nil
	})).Return(nil).Once()

	nw := NewMockNetwork(t)
	nw.On("RequestJob", mock.Anything, mock.Anything, mock.Anything).Return(&response, true).Once()

	manager := NewDefaultJobManager(
		nw,
		store,
	)

	config := RunnerConfig{}
	newJobResponse, healthy := manager.RequestJob(context.Background(), config, nil)
	require.True(t, healthy)
	require.Equal(t, response, *newJobResponse)
}

func TestStatefulJobManager_ProcessJob_Not_Resumed(t *testing.T) {
	response, err := GetSuccessfulBuild()
	require.NoError(t, err)

	cfg := RunnerConfig{}

	healthCheck := time.Now()

	job := NewJob(&response)
	job.State.SetSentTrace(11)
	job.State.UpdateHealth()

	store := NewMockJobStore(t)
	store.On("Get", job.ID).Return(job, nil)
	store.On("Update", job).Return(nil)

	trace := NewMockJobTrace(t)
	trace.On("SetPatchFunc", mock.Anything).Once()
	trace.On("SetUpdateJobFunc", mock.Anything).Once()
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

	credentials := &JobCredentials{ID: job.ID}
	newTrace, err := manager.ProcessJob(cfg, credentials)
	time.Sleep(2 * time.Second)
	require.NoError(t, err)
	assert.Equal(t, newTrace, trace)
	assert.NotEqual(t, healthCheck, job.State.GetHealthCheckAt())
}

func TestStatefulJobManager_ProcessJob_Resumed(t *testing.T) {
	response, err := GetSuccessfulBuild()
	require.NoError(t, err)

	cfg := RunnerConfig{}

	healthCheck := time.Now()

	job := NewJob(&response)
	job.State.SetSentTrace(11)
	job.State.SetBuildState(BuildRunRuntimeRunning)
	job.State.SetStage(BuildStageResolveSecrets)
	job.State.UpdateHealth()
	job.State.Resume()

	store := NewMockJobStore(t)
	store.On("Get", job.ID).Return(job, nil)
	store.On("Update", job).Return(nil)

	trace := NewMockJobTrace(t)
	// Disable has to be called as well when a Job is considered resumed
	trace.On("Disable").Once()
	trace.On("SetPatchFunc", mock.Anything).Once()
	trace.On("SetUpdateJobFunc", mock.Anything).Once()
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

	credentials := &JobCredentials{ID: job.ID}
	newTrace, err := manager.ProcessJob(cfg, credentials)
	time.Sleep(2 * time.Second)
	require.NoError(t, err)
	assert.Equal(t, newTrace, trace)
	assert.NotEqual(t, healthCheck, job.State.GetHealthCheckAt())
}
