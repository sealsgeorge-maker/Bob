package common

import (
	"fmt"
)

type JobStoreProvider interface {
	// Name returns the name of the store the provider creates. The name must match the name set in the store config.
	Name() string
	// Get returns a store instance per runner. Stores are used to store data between separate manager runs. Get will always return a valid store.
	Get(config *RunnerConfig) (JobStore, error)
}

type CompoundStoreProvider struct {
	providers []JobStoreProvider
}

func (c *CompoundStoreProvider) Name() string {
	return "unused"
}

func (c *CompoundStoreProvider) Get(config *RunnerConfig) (JobStore, error) {
	if config.Store == nil || config.Store.Name == "" {
		return NoopJobStore{}, nil
	}

	for _, provider := range c.providers {
		if provider.Name() == config.Store.Name {
			return provider.Get(config)
		}
	}

	return nil, fmt.Errorf("store %q is not supported by executor %q", config.Store.Name, config.Executor)
}

func NewCompoundStoreProvider(providers ...JobStoreProvider) *CompoundStoreProvider {
	return &CompoundStoreProvider{
		providers: providers,
	}
}

// JobStore provides persistent storage for jobs that can survive runner restarts.
// It enables resumable job execution by storing job state and metadata.
type JobStore interface {
	// Request retrieves the next available job from the store and marks it as claimed.
	// Returns nil if no jobs are available.
	Request() (*Job, error)

	// List returns all jobs currently in the store.
	List() ([]*Job, error)

	// Update persists changes to a job's state in the store.
	Update(*Job) error

	// Remove deletes a job from the store.
	Remove(*Job) error

	// Get retrieves a specific job by its ID.
	// Returns nil if the job is not found.
	Get(jobID int64) (*Job, error)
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

func (n NoopJobStore) Get(jobID int64) (*Job, error) {
	return nil, nil
}
