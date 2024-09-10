package common

import "time"

//go:generate mockery --name=JobStore --inpackage
type JobStore interface {
	Request() (*Job, error)
	Remove(*Job) error
	Update(*Job) error
	List() ([]*Job, error)
}

type jobFilter func(*StoreConfig, *Job) bool

var loadJobFilter jobFilter = func(cfg *StoreConfig, job *Job) bool {
	isRunning := job.State.GetBuildState() == BuildRunRuntimeRunning
	healthCheckTimedout := time.Since(job.State.GetHealthCheckAt()) > cfg.GetHealthTimeout()
	hasRetriesLeft := job.State.GetRetries() < cfg.GetMaxRetries()

	return isRunning && healthCheckTimedout && hasRetriesLeft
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
	state     JobState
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
