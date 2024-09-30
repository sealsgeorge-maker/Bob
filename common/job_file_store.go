package common

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"gitlab.com/gitlab-org/gitlab-runner/debounce"
)

var errEmptyStorePath = fmt.Errorf("file store path is required")

// JobFileStore is a file-based implementation of the JobStore interface.
// It's a simple store that saves jobs to disk in a directory. As such it has
// the limitation that it does not support more than one Runner Manager instance using the same store path
// this means that deployments that use multiple runners on the same machine should use a different path for each runner.
// The store allows for variable expansion in the path to allow for that scenario.
// Since the expansion happens very early on in the lifecycle of the Runner only a handful of variables are available.
// - CI_RUNNER_ID, CI_RUNNER_REVISION, CI_RUNNER_SHORT_TOKEN, CI_RUNNER_TAGS, CI_RUNNER_VERSION
// - Any environment variable that is set in the `env` section of the config.toml
type JobFileStore struct {
	codec     JobCodec
	debouncer *debounce.Debouncer
	storePath string

	// mu is used to protect the file store from concurrent file system access
	mu sync.RWMutex

	newJobScanner func() (jobScanner, error)

	canResumeFilter jobFilter
	canDeleteFilter jobFilter
}

// NewJobFileStore creates a new JobFileStore instance.
// The store config must have a non-empty path.
// The StoreConfig variable is guaranteed to be non-nil.
func NewJobFileStore(cfg *RunnerConfig) (*JobFileStore, error) {
	if cfg.Store.File == nil || cfg.Store.File.Path == nil || *cfg.Store.File.Path == "" {
		return nil, errEmptyStorePath
	}

	storePath := cfg.GetVariables().ExpandValue(*cfg.Store.File.Path)
	if err := os.MkdirAll(storePath, 0700); err != nil {
		return nil, err
	}

	// if we decide to introduce more codecs
	// we could introduce a setting in the config
	// it could also be made a parameter to store constructors
	codec := GobJobCodec{}
	return &JobFileStore{
		codec:     codec,
		debouncer: debounce.New(time.Second, 3),
		storePath: storePath,

		newJobScanner: func() (jobScanner, error) {
			return newFileStoreJobScanner(storePath, codec)
		},

		canResumeFilter: canResumeJobFilter{cfg: cfg.Store},
		canDeleteFilter: canDeleteJobFilter{cfg: cfg.Store},
	}, nil
}

// Request returns the next job that can be resumed.
func (f *JobFileStore) Request() (*Job, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()

	scanner, err := f.newJobScanner()
	if err != nil {
		return nil, err
	}

	for scanner.Scan() {
		job, _, err := scanner.Job()
		if err != nil {
			// We can't decode the file, so we skip it. Likely corrupted.
			// The error will be caught later, on Cleanup
			continue
		}

		if f.canResumeFilter.Do(job) {
			return job, nil
		}
	}

	return nil, nil
}

// List returns all jobs in the store.
func (f *JobFileStore) List() ([]*Job, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()

	scanner, err := f.newJobScanner()
	if err != nil {
		return nil, err
	}

	var jobs []*Job
	for scanner.Scan() {
		job, _, err := scanner.Job()
		if err != nil {
			// We can't decode the file, so we skip it. Likely corrupted.
			// The error will be caught later, on Cleanup
			continue
		}

		jobs = append(jobs, job)
	}

	return jobs, nil
}

// Update saves or updates a job in the store.
func (f *JobFileStore) Update(job *Job) error {
	return f.debouncer.Do(func() error {
		f.mu.Lock()
		defer f.mu.Unlock()

		file, err := os.OpenFile(f.filePath(job), os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0600)
		if err != nil {
			return err
		}
		defer file.Close()

		if err := f.codec.Encode(file, job); err != nil {
			return err
		}

		return file.Sync()
	})
}

// Remove removes a job from the store.
func (f *JobFileStore) Remove(job *Job) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.removeFile(f.filePath(job))
}

func (f *JobFileStore) removeFile(file string) error {
	err := os.Remove(file)
	if err == nil || os.IsNotExist(err) {
		return nil
	}

	return err
}

// Cleanup removes all jobs that can be deleted or are malformed.
func (f *JobFileStore) Cleanup() error {
	f.mu.Lock()
	defer f.mu.Unlock()

	scanner, err := f.newJobScanner()
	if err != nil {
		return err
	}

	var errs []error
	for scanner.Scan() {
		var shouldRemove bool
		job, file, err := scanner.Job()
		if err != nil {
			errs = append(errs, fmt.Errorf("failed to decode job %s: %w", file, err))
			shouldRemove = true
		}

		if shouldRemove || f.canDeleteFilter.Do(job) {
			file = filepath.Join(f.storePath, file)
			if err := f.removeFile(file); err != nil {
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
	return filepath.Join(f.storePath, fmt.Sprintf("%v.state", job.ID))
}

//go:generate mockery --name=jobScanner --inpackage
type jobScanner interface {
	Scan() bool
	Job() (*Job, string, error)
}

type fileStoreJobScanner struct {
	decoder JobDecoder
	files   []string

	file string
	idx  int
}

func newFileStoreJobScanner(storePath string, decoder JobDecoder) (*fileStoreJobScanner, error) {
	dirEntries, err := os.ReadDir(storePath)
	if err != nil {
		return nil, err
	}

	var files []string
	for _, dirEntry := range dirEntries {
		files = append(files, filepath.Join(storePath, dirEntry.Name()))
	}

	return &fileStoreJobScanner{
		decoder: decoder,
		files:   files,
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

func (f *fileStoreJobScanner) Job() (*Job, string, error) {
	file, err := os.OpenFile(f.file, os.O_RDWR|os.O_APPEND, 0600)
	if err != nil {
		return nil, "", err
	}
	defer file.Close()

	job := NewJob(nil)

	if err := f.decoder.Decode(file, job); err != nil {
		return nil, file.Name(), err
	}

	return job, file.Name(), nil
}
