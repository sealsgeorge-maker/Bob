package common

type JobStore interface {
	Remove(jobID int64) error
	Request() (*Job, error)
	Update(job *Job, update JobStoreUpdate) error
}

type JobStoreUpdateType string

const (
	JobStoreUpdateHealth JobStoreUpdateType = "health"
	JobStoreUpdateState  JobStoreUpdateType = "state"
	JobStoreUpdateTrace  JobStoreUpdateType = "trace"
	JobStoreUpdateResume JobStoreUpdateType = "resume"
)

type JobStoreUpdate struct {
	update    JobStoreUpdateType
	state     BuildRuntimeState
	sentTrace int64
}

type NoopJobStore struct{}

func (n NoopJobStore) Remove(_ int64) error {
	return nil
}

func (n NoopJobStore) Request() (*Job, error) {
	return nil, nil
}

func (n NoopJobStore) Update(_ *Job, _ JobStoreUpdate) error {
	return nil
}
