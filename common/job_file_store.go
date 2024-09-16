package common

import (
	"encoding/gob"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"gitlab.com/gitlab-org/gitlab-runner/debounce"
)

type JobFileStore struct {
	cfg       *StoreConfig
	debouncer *debounce.Debouncer
}

func NewJobFileStore(cfg *StoreConfig) (*JobFileStore, error) {
	if cfg.File == nil || cfg.File.Path == nil || *cfg.File.Path == "" {
		return nil, fmt.Errorf("file store path is required")
	}

	if err := os.MkdirAll(*cfg.File.Path, 0700); err != nil {
		return nil, err
	}

	if err := cleanup(cfg); err != nil {
		return nil, err
	}

	return &JobFileStore{
		cfg:       cfg,
		debouncer: debounce.New(5*time.Second, 3),
	}, nil
}

func (f *JobFileStore) loadEntry(predicate func(*Job) bool) (*Job, error) {
	files, err := files(f.cfg)
	if err != nil {
		return nil, err
	}

	for _, file := range files {
		job, err := decodeJob(file)
		if err != nil {
			// We can't decode the file, so we skip it.
			// The error will be logged later, when we periodically cleanup the store.
			continue
		}

		if predicate(job) {
			return job, nil
		}
	}

	return nil, nil
}

func (f *JobFileStore) file(job *Job) string {
	return filepath.Join(*f.cfg.File.Path, fmt.Sprintf("%v.state", job.ID))
}

func decodeJob(file string) (*Job, error) {
	f, err := os.OpenFile(file, os.O_RDWR|os.O_APPEND, 0600)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	decoder := gob.NewDecoder(f)
	job := NewJob(nil)
	if err := decoder.Decode(job); err != nil {
		return nil, err
	}

	return job, nil
}

func (f *JobFileStore) Request() (*Job, error) {
	job, err := f.loadEntry(func(job *Job) bool {
		running := job.State.GetBuildState() == BuildRunRuntimeRunning
		healthCheckIsTooOld := time.Since(job.State.GetHealthCheckAt()) > f.cfg.GetHealthTimeout()
		hasRetries := job.State.GetRetries() < f.cfg.GetMaxRetries()
		return running && healthCheckIsTooOld && hasRetries
	})
	if err != nil {
		return nil, err
	}

	if job == nil {
		return nil, nil
	}

	return job, nil
}

func (f *JobFileStore) List() ([]*Job, error) {
	files, err := files(f.cfg)
	if err != nil {
		return nil, err
	}

	var jobs []*Job
	for _, file := range files {
		job, err := decodeJob(file)
		if err != nil {
			return nil, err
		}

		jobs = append(jobs, job)
	}

	return jobs, nil
}

func (f *JobFileStore) Update(job *Job) error {
	return f.debouncer.Do(func() error {
		return f.save(job)
	})
}

func (f *JobFileStore) save(job *Job) error {
	filename := f.file(job)

	file, err := os.OpenFile(filename, os.O_CREATE|os.O_RDWR|os.O_TRUNC|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer file.Close()

	encoder := gob.NewEncoder(file)
	return encoder.Encode(job)
}

func (f *JobFileStore) Remove(job *Job) error {
	err := os.Remove(f.file(job))
	if err == nil || os.IsNotExist(err) {
		return nil
	}

	return err
}

func files(cfg *StoreConfig) ([]string, error) {
	dirEntries, err := os.ReadDir(*cfg.File.Path)
	if err != nil {
		return nil, err
	}

	var entries []string
	for _, dirEntry := range dirEntries {
		if dirEntry.IsDir() {
			continue
		}

		entries = append(entries, filepath.Join(*cfg.File.Path, dirEntry.Name()))
	}

	return entries, nil
}

func cleanup(cfg *StoreConfig) error {
	files, err := files(cfg)
	if err != nil {
		return err
	}

	var errs []error
	for _, file := range files {
		job, err := decodeJob(file)
		if err != nil {
			errs = append(errs, fmt.Errorf("failed to decode job %s, will be removed: %w", filepath.Base(file), err))
			if err := os.Remove(file); err != nil {
				errs = append(errs, fmt.Errorf("failed to remove job %s: %w", filepath.Base(file), err))
			}

			continue
		}

		buildState := job.State.GetBuildState()
		stateStopped := buildState != BuildRunStatePending && buildState != BuildRunRuntimeRunning
		hasNoMoreRetries := job.State.GetRetries() >= cfg.GetMaxRetries()
		isStale := time.Since(job.State.GetHealthCheckAt()) > cfg.GetStaleTimeout()
		if stateStopped || isStale || hasNoMoreRetries {
			if err := os.Remove(file); err != nil {
				errs = append(errs, fmt.Errorf("failed to remove job %s with id %d: %w", filepath.Base(file), job.ID, err))
			}
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("errors during job store cleanup: %v", errs)
	}

	return nil
}
