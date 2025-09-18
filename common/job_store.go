package common

type JobStoreProvider interface {
	// Name returns the name of the store the provider creates. The name must match the name set in the store config.
	Name() string
	// Get returns a store instance per runner. Stores are used to store data between separate manager runs. Get will always return a valid store.
	Get(config *RunnerConfig) (JobStore, error)
}

type JobStore interface {
	Request() (*Job, error)
	List() ([]*Job, error)
	Update(*Job) error
	Remove(*Job) error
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
