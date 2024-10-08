package common

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/sirupsen/logrus"
)

var errEmptyStorePath = fmt.Errorf("file store path is required")

type fileJobStoreProvider struct {
	sync.Mutex

	m map[string]*JobFileStore
}

var fileJobStoreProviderInstance = &fileJobStoreProvider{}

func (f *fileJobStoreProvider) Get(config *RunnerConfig) (JobStore, error) {
	f.Lock()
	defer f.Unlock()

	if f.m == nil {
		f.m = make(map[string]*JobFileStore)
	}

	if config.Store.File == nil || config.Store.File.Path == nil || *config.Store.File.Path == "" {
		return nil, errEmptyStorePath
	}

	storePath := config.GetVariables().ExpandValue(*config.Store.File.Path)
	if store, ok := f.m[storePath]; ok {
		return store, nil
	}

	if err := os.MkdirAll(storePath, 0700); err != nil {
		return nil, err
	}

	f.m[storePath] = NewJobFileStore(storePath, config.Store, config.Log())
	return f.m[storePath], nil
}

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
	storePath string

	// mu is used to protect the file store from concurrent file system access
	mu sync.Mutex

	newJobScanner func() (jobScanner, error)

	canResumeFilter jobFilter
	canDeleteFilter jobFilter

	logger logrus.FieldLogger
}

// NewJobFileStore creates a new JobFileStore instance.
// The store config must have a non-empty path.
// The StoreConfig variable is guaranteed to be non-nil.
func NewJobFileStore(storePath string, storeConfig *StoreConfig, logger logrus.FieldLogger) *JobFileStore {
	// if we decide to introduce more codecs
	// we could introduce a setting in the config
	// it could also be made a parameter to store constructors
	codec := GobJobCodec{}
	return &JobFileStore{
		codec:     codec,
		storePath: storePath,

		newJobScanner: func() (jobScanner, error) {
			return newFileStoreJobScanner(storePath, codec)
		},

		canResumeFilter: canResumeJobFilter{cfg: storeConfig},
		canDeleteFilter: canDeleteJobFilter{cfg: storeConfig},

		logger: logger.WithField("store", StoreNameFile),
	}
}

// Request returns the next job that can be resumed.
func (f *JobFileStore) Request() (*Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	scanner, err := f.newJobScanner()
	if err != nil {
		return nil, err
	}

	for scanner.Scan() {
		job, _, err := scanner.Job()
		if err != nil {
			// We can't decode the file, so we skip it. Likely corrupted.
			f.logger.WithError(err).Warningln("Error decoding job file on Request")
			continue
		}

		if f.canDeleteFilter.Do(job) {
			if err := f.removeJob(job); err != nil {
				return nil, err
			}
		} else if f.canResumeFilter.Do(job) {
			return job, nil
		}
	}

	return nil, nil
}

// List returns all jobs in the store.
func (f *JobFileStore) List() ([]*Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	scanner, err := f.newJobScanner()
	if err != nil {
		return nil, err
	}

	var jobs []*Job
	for scanner.Scan() {
		job, _, err := scanner.Job()
		if err != nil {
			// We can't decode the file, so we skip it. Likely corrupted.
			f.logger.WithError(err).Warningln("Error decoding job file on List")
			continue
		}

		jobs = append(jobs, job)
	}

	return jobs, nil
}

// Update saves or updates a job in the store.
func (f *JobFileStore) Update(job *Job) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	file, err := os.OpenFile(f.filePathTmp(job), os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer file.Close()

	if err := f.codec.Encode(file, job); err != nil {
		return err
	}

	if err := file.Sync(); err != nil {
		return err
	}

	return os.Rename(f.filePathTmp(job), f.filePath(job))
}

// Remove removes a job from the store.
func (f *JobFileStore) Remove(job *Job) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.removeJob(job)
}

func (f *JobFileStore) removeJob(job *Job) error {
	for _, file := range []string{f.filePath(job), f.filePathTmp(job)} {
		err := os.Remove(file)
		if err == nil || os.IsNotExist(err) {
			continue
		}

		return err
	}

	return nil
}

func (f *JobFileStore) filePath(job *Job) string {
	return filepath.Join(f.storePath, fmt.Sprintf("%v.state", job.ID))
}

func (f *JobFileStore) filePathTmp(job *Job) string {
	return f.filePath(job) + ".tmp"
}

//go:generate mockery --name=jobScanner --inpackage
type jobScanner interface {
	Scan() bool
	Job() (*Job, string, error)
}

type fileStoreJobScanner struct {
	decoder JobDecoder
	files   map[string][]string
	jobIDs  []string

	idx int
}

func newFileStoreJobScanner(storePath string, decoder JobDecoder) (*fileStoreJobScanner, error) {
	dirEntries, err := os.ReadDir(storePath)
	if err != nil {
		return nil, err
	}

	// TODO: I'll make all this a bit nicer
	files := map[string][]string{}
	for _, dirEntry := range dirEntries {
		file := dirEntry.Name()
		idx := strings.Index(file, ".")
		id := dirEntry.Name()[:idx]

		if len(files[id]) == 0 {
			files[id] = make([]string, 2)
		}

		var fileIndex int
		if strings.HasSuffix(file, ".tmp") {
			fileIndex = 1
		}

		files[id][fileIndex] = filepath.Join(storePath, dirEntry.Name())
	}

	jobIDs := make([]string, 0, len(files))
	for k := range files {
		jobIDs = append(jobIDs, k)
	}

	return &fileStoreJobScanner{
		decoder: decoder,
		files:   files,
		jobIDs:  jobIDs,
		idx:     -1,
	}, nil
}

func (f *fileStoreJobScanner) Scan() bool {
	f.idx++

	if f.idx >= len(f.jobIDs) {
		return false
	}

	return true
}

func (f *fileStoreJobScanner) Job() (*Job, string, error) {
	var decodeErr error
	var fileName string
	for _, file := range f.files[f.jobIDs[f.idx]] {
		fileName = file

		file, err := os.OpenFile(file, os.O_RDONLY, 0600)
		if err != nil {
			return nil, "", err
		}
		defer file.Close()

		job := NewJob(nil)

		if err := f.decoder.Decode(file, job); err != nil {
			decodeErr = err
			continue
		}

		return job, file.Name(), nil
	}

	return nil, fileName, decodeErr
}
