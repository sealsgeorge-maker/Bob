package common

import (
	"encoding/gob"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"gitlab.com/gitlab-org/gitlab-runner/debounce"
)

type JobFileStore struct {
	cfg       *RunnerConfig
	debouncer *debounce.Debouncer

	// mu is used to protect the file store from concurrent file system access
	mu sync.Mutex

	canResumeFilter jobFilter
	canDeleteFilter jobFilter
}

func NewJobFileStore(cfg *RunnerConfig) (*JobFileStore, error) {
	if cfg.Store.File == nil || cfg.Store.File.Path == nil || *cfg.Store.File.Path == "" {
		return nil, fmt.Errorf("file store path is required")
	}

	if err := os.MkdirAll(storePath(cfg), 0700); err != nil {
		return nil, err
	}

	return &JobFileStore{
		cfg:       cfg,
		debouncer: debounce.New(time.Second, 3),

		canResumeFilter: canResumeJobFilter{cfg: cfg.Store},
		canDeleteFilter: canDeleteJobFilter{cfg: cfg.Store},
	}, nil
}

func (f *JobFileStore) Request() (*Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	scanner, err := newFileStoreJobScanner(storePath(f.cfg))
	if err != nil {
		return nil, err
	}

	for scanner.Scan() {
		job, err := scanner.Job()
		if err != nil {
			// We can't decode the file, so we skip it.
			// The error will be caught later, on Cleanup
			continue
		}

		if f.canResumeFilter.Do(job) {
			return job, nil
		}
	}

	return nil, nil
}

func (f *JobFileStore) List() ([]*Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	scanner, err := newFileStoreJobScanner(storePath(f.cfg))
	if err != nil {
		return nil, err
	}

	var jobs []*Job
	for scanner.Scan() {
		job, err := scanner.Job()
		if err != nil {
			return nil, err
		}

		jobs = append(jobs, job)
	}

	return jobs, nil
}

func (f *JobFileStore) Update(job *Job) error {
	return f.debouncer.Do(func() error {
		f.mu.Lock()
		defer f.mu.Unlock()

		file, err := os.OpenFile(f.filePath(job), os.O_CREATE|os.O_RDWR|os.O_TRUNC|os.O_APPEND, 0600)
		if err != nil {
			return err
		}
		defer file.Close()

		encoder := gob.NewEncoder(file)
		if err := encoder.Encode(job); err != nil {
			return err
		}

		return file.Sync()
	})
}

func (f *JobFileStore) Remove(job *Job) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	err := os.Remove(f.filePath(job))
	if err == nil || os.IsNotExist(err) {
		return nil
	}

	return err
}

func (f *JobFileStore) Cleanup() error {
	f.mu.Lock()
	defer f.mu.Unlock()

	scanner, err := newFileStoreJobScanner(storePath(f.cfg))
	if err != nil {
		return err
	}

	var errs []error
	for scanner.Scan() {
		var shouldRemove bool
		job, err := scanner.Job()
		if err != nil {
			errs = append(errs, fmt.Errorf("failed to decode job %d, will be removed: %w", job.ID, err))
			shouldRemove = true
		}

		if shouldRemove || f.canDeleteFilter.Do(job) {
			if err := f.Remove(job); err != nil {
				errs = append(errs, fmt.Errorf("failed to remove job %d: %w", job.ID, err))
			}
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("errors during job store cleanup: %v", errs)
	}

	return nil
}

func (f *JobFileStore) filePath(job *Job) string {
	return filepath.Join(storePath(f.cfg), fmt.Sprintf("%v.state", job.ID))
}

func storePath(cfg *RunnerConfig) string {
	return cfg.GetVariables().ExpandValue(*cfg.Store.File.Path)
}

type fileStoreJobScanner struct {
	files []string

	file string
	idx  int
}

func newFileStoreJobScanner(storePath string) (*fileStoreJobScanner, error) {
	dirEntries, err := os.ReadDir(storePath)
	if err != nil {
		return nil, err
	}

	var files []string
	for _, dirEntry := range dirEntries {
		files = append(files, filepath.Join(storePath, dirEntry.Name()))
	}

	return &fileStoreJobScanner{
		files: files,
	}, nil
}

func (f *fileStoreJobScanner) Scan() bool {
	if f.idx >= len(f.files) {
		return false
	}

	f.file = f.files[f.idx]
	f.idx++

	return true
}

func (f *fileStoreJobScanner) Job() (*Job, error) {
	file, err := os.OpenFile(f.file, os.O_RDWR|os.O_APPEND, 0600)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	decoder := gob.NewDecoder(file)
	job := NewJob(nil)
	if err := decoder.Decode(job); err != nil {
		return nil, err
	}

	return job, nil
}
