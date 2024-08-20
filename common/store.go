package common

type Store struct {
	job JobStore
}

func NewStore(jobStore JobStore) *Store {
	return &Store{
		job: jobStore,
	}
}

func NewNoopStore() *Store {
	return NewStore(NoopJobStore{})
}

func (s *Store) Job() JobStore {
	return s.job
}
