package common

// MemoryJobStore is used only in tests
type MemoryJobStore struct {
	cfg *StoreConfig

	jobs []*Job
}

func NewMemoryJobStore(cfg *StoreConfig) *MemoryJobStore {
	return &MemoryJobStore{cfg: cfg, jobs: make([]*Job, 0)}
}

func (m *MemoryJobStore) Request() (*Job, error) {
	for _, job := range m.jobs {
		if loadJobFilter(m.cfg, job) {
			return job, nil
		}
	}

	return nil, nil
}

func (m *MemoryJobStore) Remove(job *Job) error {
	for i, j := range m.jobs {
		if j.ID == job.ID {
			m.jobs = append(m.jobs[:i], m.jobs[i+1:]...)
			return nil
		}
	}

	return nil
}

func (m *MemoryJobStore) Update(job *Job) error {
	for _, j := range m.jobs {
		if j.ID == job.ID {
			return nil
		}
	}

	m.jobs = append(m.jobs, job)

	return nil
}

func (m *MemoryJobStore) List() ([]*Job, error) {
	return m.jobs, nil
}
