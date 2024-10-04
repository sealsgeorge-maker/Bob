package common

import (
	"fmt"
	"time"
)

const (
	StoreNameFile = "file"
)

func GetStoreProvider(e ExecutorProvider, config *RunnerConfig) (JobStoreProvider, error) {
	noop := noopJobStoreProvider{}

	if config.Store == nil || config.Store.Name == "" {
		return noop, nil
	}

	var found bool
	for _, store := range e.GetSupportedStores() {
		if store == config.Store.Name {
			found = true
			break
		}
	}

	if !found {
		return noop, fmt.Errorf("store %q is not supported by executor %q", config.Store.Name, config.Executor)
	}

	if config.Store.Name == StoreNameFile {
		return fileJobStoreProviderInstance, nil
	}

	return noop, nil
}

type JobStoreProvider interface {
	// Get returns a store instance per runner. Stores are used to store data between separate manager runs. Get will always return a valid store.
	Get(config *RunnerConfig) (JobStore, error)
}

const (
	StoreNameFile = "file"
)

//go:generate mockery --name=JobStore --inpackage
type JobStore interface {
	Request() (*Job, error)
	List() ([]*Job, error)
	Update(*Job) error
	Remove(*Job) error
}

type JobStoreUpdateType string

const (
	JobStoreUpdateHealth JobStoreUpdateType = "health"
	JobStoreUpdateRemove JobStoreUpdateType = "remove"
	JobStoreUpdateTrace  JobStoreUpdateType = "trace"
	JobStoreUpdateResume JobStoreUpdateType = "resume"
)

type JobStoreUpdate struct {
	ev        JobStoreUpdateType
	sentTrace int64
}

type noopJobStoreProvider struct {
}

func (noopJobStoreProvider) Get(_ *RunnerConfig) (JobStore, error) {
	return NoopJobStore{}, nil
}

type NoopJobStore struct{}

func (n NoopJobStore) Request() (*Job, error) {
	return nil, nil
}

func (n NoopJobStore) Remove(_ *Job) error {
	return nil
}

func (n NoopJobStore) Update(_ *Job) error {
	return nil
}

func (n NoopJobStore) List() ([]*Job, error) {
	return nil, nil
}

//go:generate mockery --name=jobFilter --inpackage
type jobFilter interface {
	Do(*Job) bool
}

type canResumeJobFilter struct {
	cfg *StoreConfig
}

func (f canResumeJobFilter) Do(job *Job) bool {
	return (job.State.GetBuildState() == BuildRunRuntimeRunning || job.State.GetBuildState() == BuildRunStatePending) &&
		time.Since(job.State.GetHealthCheckAt()) > f.cfg.GetHealthTimeout() &&
		job.State.GetRetries() < f.cfg.GetMaxRetries()
}

type canDeleteJobFilter struct {
	cfg *StoreConfig
}

func (f canDeleteJobFilter) Do(job *Job) bool {
	buildState := job.State.GetBuildState()

	isFailedState := buildState == BuildRunRuntimeCanceled ||
		buildState == BuildRunRuntimeFailed ||
		buildState == BuildRunRuntimeTerminated ||
		buildState == BuildRunRuntimeTimedout
	isStale := time.Since(job.State.GetHealthCheckAt()) > f.cfg.GetStaleTimeout()
	isOverRetryLimit := time.Since(job.State.GetHealthCheckAt()) > f.cfg.GetHealthTimeout() &&
		job.State.GetRetries() >= f.cfg.GetMaxRetries()

	return isFailedState || isStale || isOverRetryLimit
}
