package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/sirupsen/logrus"
	"gitlab.com/gitlab-org/gitlab-runner/common"
)

const (
	fileStoreType = "file"
	windowsOS     = "windows"
)

var (
	errEmptyStorePath   = fmt.Errorf("file store path is required")
	errInvalidStorePath = fmt.Errorf("file store path contains invalid characters or traversal sequences")
	errUnsafeStorePath  = fmt.Errorf("file store path is outside allowed directories")

	// Simple metrics for fault tolerance operations
	faultToleranceOpsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "gitlab_runner_fault_tolerance_operations_total",
			Help: "Total fault tolerance operations by type and result",
		},
		[]string{"operation", "result"},
	)
)

// recordOperation records a fault tolerance operation
func recordOperation(logger logrus.FieldLogger, operation, result string) {
	counter, err := faultToleranceOpsTotal.GetMetricWith(prometheus.Labels{
		"operation": operation,
		"result":    result,
	})
	if err != nil {
		logger.WithError(err).Warning("Failed to record fault tolerance metric")
		return
	}
	counter.Inc()
}

type fileStoreProvider struct {
	sync.Mutex

	m map[string]*jobFileStore
}

var fileProviderInstance = &fileStoreProvider{}

func FileProvider() common.JobStoreProvider {
	return fileProviderInstance
}

func (f *fileStoreProvider) Name() string {
	return fileStoreType
}

// Get returns a JobStore instance for the given RunnerConfig. One store instance is created per store path.
// This way, the same store instance can be shared between multiple builds.
// The store provider allows for variable expansion in the path.
// Since the expansion happens very early on in the lifecycle of the Runner only a handful of variables are available.
// CI_* and any environment variable that is set in the `env` section of the config.toml
func (f *fileStoreProvider) Get(config *common.RunnerConfig) (common.JobStore, error) {
	f.Lock()
	defer f.Unlock()

	if f.m == nil {
		f.m = make(map[string]*jobFileStore)
	}

	if config.Store.File == nil || config.Store.File.Path == nil || *config.Store.File.Path == "" {
		return nil, errEmptyStorePath
	}

	storePath := config.GetVariables().ExpandValue(*config.Store.File.Path)

	// Validate the path for security
	if err := validateStorePath(storePath); err != nil {
		return nil, err
	}

	if store, ok := f.m[storePath]; ok {
		return store, nil
	}

	if err := os.MkdirAll(storePath, 0700); err != nil {
		return nil, err
	}

	f.m[storePath] = newJobFileStore(storePath, config.Store, config.Log())
	return f.m[storePath], nil
}

// jobFileStore is a file-based implementation of the JobStore interface.
// It's a simple store that saves jobs to disk in a directory. As such it has
// the limitation that it does not support more than one Runner Manager instance using the same store path
// this means that deployments that use multiple runners on the same machine should use a different path for each runner.
// This store is synchronized with a mutex to prevent concurrent access to the file system.
// A single instance per store path should be used.
type jobFileStore struct {
	codec     jobCodec
	storePath string

	// mu is used to protect the file store from concurrent file system access
	mu sync.Mutex

	newJobScanner func() (jobScanner, error)

	canResumeFilter jobFilter
	canDeleteFilter jobFilter

	logger logrus.FieldLogger

	// jobCache maintains references to loaded jobs to ensure the same instance is returned
	jobCache map[int64]*common.Job
}

// newJobFileStore creates a new jobFileStore instance.
// The store config must have a non-empty path.
// The StoreConfig variable is guaranteed to be non-nil.
func newJobFileStore(storePath string, storeConfig *common.StoreConfig, logger logrus.FieldLogger) *jobFileStore {
	// if we decide to introduce more codecs
	// we could introduce a setting in the config
	// it could also be made a parameter to store constructors
	codec := gobJobCodec{}
	storeLogger := logger.WithField("store", FileProvider().Name())

	return &jobFileStore{
		codec:     codec,
		storePath: storePath,

		newJobScanner: func() (jobScanner, error) {
			return newFileStoreJobScanner(storePath, codec)
		},

		canResumeFilter: newCanResumeJobFilter(storeConfig, storeLogger),
		canDeleteFilter: newCanDeleteJobFilter(storeConfig, storeLogger),

		logger:   storeLogger,
		jobCache: make(map[int64]*common.Job),
	}
}

// Request returns the next job that can be resumed.
func (f *jobFileStore) Request() (*common.Job, error) {
	startTime := time.Now()
	f.logger.WithFields(logrus.Fields{
		"operation":       "Request",
		"fault_tolerance": true,
		"component":       "job_store",
	}).Debugln("Starting job request operation")

	f.mu.Lock()
	defer f.mu.Unlock()
	f.logger.Debugln("Request: Acquired lock")

	scanner, err := f.newJobScanner()
	if err != nil {
		f.logger.WithError(err).Errorln("Request: Failed to create job scanner")
		return nil, err
	}
	f.logger.Debugln("Request: Created job scanner successfully")

	scannedJobs := 0
	for scanner.Scan() {
		scannedJobs++
		job, err := scanner.Job()
		if err != nil {
			// We can't decode the file, so we skip it. Likely corrupted.
			f.logger.WithError(err).WithFields(logrus.Fields{
				"scanned_jobs":    scannedJobs,
				"operation":       "Request",
				"fault_tolerance": true,
			}).Warningln("Error decoding job file, skipping")
			continue
		}

		f.logger.WithFields(logrus.Fields{
			"job_id":    job.ID,
			"job_state": job.State,
		}).Debugln("Request: Processing job")

		switch {
		case f.canDeleteFilter(job):
			f.logger.WithFields(logrus.Fields{
				"job_id":          job.ID,
				"operation":       "Request",
				"fault_tolerance": true,
				"action":          "delete",
			}).Debugln("Job marked for deletion")
			if err := f.removeJob(job); err != nil {
				f.logger.WithError(err).WithFields(logrus.Fields{
					"job_id":          job.ID,
					"operation":       "Request",
					"fault_tolerance": true,
					"action":          "remove",
				}).Errorln("Failed to remove job")
				return nil, err
			}
			// Remove from cache since job was deleted
			delete(f.jobCache, job.ID)
			f.logger.WithFields(logrus.Fields{
				"job_id":          job.ID,
				"operation":       "Request",
				"fault_tolerance": true,
				"action":          "removed",
			}).Debugln("Successfully removed job and cleared from cache")
		case f.canResumeFilter(job):
			f.logger.WithFields(logrus.Fields{
				"job_id":          job.ID,
				"operation":       "Request",
				"fault_tolerance": true,
				"action":          "resume",
				"job_state":       job.State.String(),
			}).Info("Found resumable job")

			// Check if job is already cached, if so use cached reference for consistency
			if cachedJob, exists := f.jobCache[job.ID]; exists {
				f.logger.WithField("job_id", job.ID).Debugln("Request: Using cached job reference")
				return cachedJob, nil
			}

			// Cache the job for future requests
			f.jobCache[job.ID] = job
			f.logger.WithField("job_id", job.ID).Debugln("Request: Cached job reference for future use")

			// Record successful resume metric
			recordOperation(f.logger, "request", "success")
			f.logger.WithFields(logrus.Fields{
				"job_id":          job.ID,
				"operation":       "Request",
				"fault_tolerance": true,
				"duration_ms":     time.Since(startTime).Milliseconds(),
				"scanned_jobs":    scannedJobs,
			}).Info("Job resumed successfully")

			return job, nil
		default:
			f.logger.WithFields(logrus.Fields{
				"job_id":          job.ID,
				"operation":       "Request",
				"fault_tolerance": true,
				"action":          "skip",
			}).Debugln("Job not eligible for resume or deletion")
		}
	}

	// Record no job found result
	recordOperation(f.logger, "request", "no_job_found")
	f.logger.WithFields(logrus.Fields{
		"scanned_jobs":    scannedJobs,
		"operation":       "Request",
		"fault_tolerance": true,
		"duration_ms":     time.Since(startTime).Milliseconds(),
	}).Debugln("No resumable job found")
	return nil, nil
}

// List returns all jobs in the store.
func (f *jobFileStore) List() ([]*common.Job, error) {
	f.logger.WithFields(logrus.Fields{
		"operation":       "List",
		"fault_tolerance": true,
		"component":       "job_store",
	}).Debugln("Starting job listing operation")

	f.mu.Lock()
	defer f.mu.Unlock()
	f.logger.Debugln("List: Acquired lock")

	scanner, err := f.newJobScanner()
	if err != nil {
		f.logger.WithError(err).Errorln("List: Failed to create job scanner")
		return nil, err
	}
	f.logger.Debugln("List: Created job scanner successfully")

	var jobs []*common.Job
	scannedFiles := 0
	skippedFiles := 0

	for scanner.Scan() {
		scannedFiles++
		job, err := scanner.Job()
		if err != nil {
			// We can't decode the file, so we skip it. Likely corrupted.
			skippedFiles++
			f.logger.WithError(err).WithFields(logrus.Fields{
				"scanned_files": scannedFiles,
				"skipped_files": skippedFiles,
			}).Warningln("List: Error decoding job file, skipping")
			continue
		}

		f.logger.WithFields(logrus.Fields{
			"job_id":    job.ID,
			"job_state": job.State,
		}).Debugln("List: Found job")

		// Cache the job for future Get() calls to ensure same reference
		if existingJob, exists := f.jobCache[job.ID]; !exists {
			f.jobCache[job.ID] = job
			f.logger.WithField("job_id", job.ID).Debugln("List: Cached job reference for future Get() calls")
			jobs = append(jobs, job)
		} else {
			f.logger.WithField("job_id", job.ID).Debugln("List: Using cached job reference")
			jobs = append(jobs, existingJob)
		}
	}

	f.logger.WithFields(logrus.Fields{
		"total_jobs":    len(jobs),
		"scanned_files": scannedFiles,
		"skipped_files": skippedFiles,
	}).Debugln("List: Completed job listing")

	return jobs, nil
}

// Update saves or updates a job in the store.
// The Update method uses a common method of writing the data to a temporary file and then renaming it to the final file.
// This works on POSIX compliant file systems and is atomic but is not guaranteed to work on all file systems, especially
// networked file systems. The method is used to prevent data corruption in case of a crash.
// This is why the file store combines this technique with reading from both the actual and temporary file in the scanner.
func (f *jobFileStore) Update(job *common.Job) error {
	startTime := time.Now()
	f.logger.WithFields(logrus.Fields{
		"job_id":          job.ID,
		"job_state":       job.State.String(),
		"operation":       "Update",
		"fault_tolerance": true,
		"component":       "job_store",
	}).Debugln("Starting job update operation")

	f.mu.Lock()
	defer f.mu.Unlock()
	f.logger.WithField("job_id", job.ID).Debugln("Update: Acquired lock")

	tmpPath := f.filePathTmp(job)
	finalPath := f.filePath(job)

	f.logger.WithFields(logrus.Fields{
		"job_id":     job.ID,
		"tmp_path":   tmpPath,
		"final_path": finalPath,
	}).Debugln("Update: Opening temporary file for writing")

	file, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0600)
	if err != nil {
		f.logger.WithError(err).WithFields(logrus.Fields{
			"job_id":   job.ID,
			"tmp_path": tmpPath,
		}).Errorln("Update: Failed to open temporary file")

		// Record failure metric
		recordOperation(f.logger, "update", "failure")
		return err
	}
	defer file.Close()

	f.logger.WithField("job_id", job.ID).Debugln("Update: Encoding job to temporary file")
	if err := f.codec.Encode(file, job); err != nil {
		f.logger.WithError(err).WithFields(logrus.Fields{
			"job_id":          job.ID,
			"operation":       "Update",
			"fault_tolerance": true,
		}).Errorln("Failed to encode job")

		// Record failure metric
		recordOperation(f.logger, "update", "failure")
		return err
	}

	f.logger.WithField("job_id", job.ID).Debugln("Update: Syncing file to disk")
	if err := file.Sync(); err != nil {
		f.logger.WithError(err).WithFields(logrus.Fields{
			"job_id":          job.ID,
			"operation":       "Update",
			"fault_tolerance": true,
		}).Errorln("Failed to sync file")

		// Record failure metric
		recordOperation(f.logger, "update", "failure")
		return err
	}

	f.logger.WithField("job_id", job.ID).Debugln("Update: Closing temporary file")
	if err := file.Close(); err != nil {
		f.logger.WithError(err).WithFields(logrus.Fields{
			"job_id":          job.ID,
			"operation":       "Update",
			"fault_tolerance": true,
		}).Errorln("Failed to close file")

		// Record failure metric
		recordOperation(f.logger, "update", "failure")
		return err
	}

	f.logger.WithFields(logrus.Fields{
		"job_id":     job.ID,
		"tmp_path":   tmpPath,
		"final_path": finalPath,
	}).Debugln("Update: Renaming temporary file to final path")

	if err := os.Rename(tmpPath, finalPath); err != nil {
		f.logger.WithError(err).WithFields(logrus.Fields{
			"job_id":     job.ID,
			"tmp_path":   tmpPath,
			"final_path": finalPath,
		}).Errorln("Update: Failed to rename file")

		// Record failure metric
		recordOperation(f.logger, "update", "failure")
		return err
	}

	// Ensure cache has the updated job reference
	f.jobCache[job.ID] = job

	// Record success metric
	recordOperation(f.logger, "update", "success")
	f.logger.WithFields(logrus.Fields{
		"job_id":          job.ID,
		"operation":       "Update",
		"fault_tolerance": true,
		"duration_ms":     time.Since(startTime).Milliseconds(),
	}).Debugln("Successfully updated job and refreshed cache")
	return nil
}

// Remove removes a job from the store.
func (f *jobFileStore) Remove(job *common.Job) error {
	startTime := time.Now()
	f.logger.WithFields(logrus.Fields{
		"job_id":          job.ID,
		"operation":       "Remove",
		"fault_tolerance": true,
		"component":       "job_store",
	}).Debugln("Starting job removal operation")

	f.mu.Lock()
	defer f.mu.Unlock()
	f.logger.WithField("job_id", job.ID).Debugln("Remove: Acquired lock")

	err := f.removeJob(job)
	if err != nil {
		f.logger.WithError(err).WithFields(logrus.Fields{
			"job_id":          job.ID,
			"operation":       "Remove",
			"fault_tolerance": true,
		}).Errorln("Failed to remove job")

		// Record failure metric
		recordOperation(f.logger, "remove", "failure")
		return err
	}

	// Remove from cache
	delete(f.jobCache, job.ID)

	// Record success metric
	recordOperation(f.logger, "remove", "success")
	f.logger.WithFields(logrus.Fields{
		"job_id":          job.ID,
		"operation":       "Remove",
		"fault_tolerance": true,
		"duration_ms":     time.Since(startTime).Milliseconds(),
	}).Debugln("Removed job from cache and successfully removed job from disk")

	return nil
}

func (f *jobFileStore) Get(jobID int64) (*common.Job, error) {
	f.logger.WithFields(logrus.Fields{
		"job_id":          jobID,
		"operation":       "Get",
		"fault_tolerance": true,
		"component":       "job_store",
	}).Debugln("Starting job retrieval operation")

	f.mu.Lock()
	defer f.mu.Unlock()
	f.logger.WithField("job_id", jobID).Debugln("Get: Acquired lock")

	// Check cache first
	if cachedJob, exists := f.jobCache[jobID]; exists {
		f.logger.WithFields(logrus.Fields{
			"job_id":          jobID,
			"operation":       "Get",
			"fault_tolerance": true,
			"source":          "cache",
		}).Debugln("Found job in cache, returning cached reference")
		return cachedJob, nil
	}
	f.logger.WithField("job_id", jobID).Debugln("Get: Job not in cache, loading from disk")

	scanner, err := f.newJobScanner()
	if err != nil {
		f.logger.WithError(err).WithFields(logrus.Fields{
			"job_id":          jobID,
			"operation":       "Get",
			"fault_tolerance": true,
		}).Errorln("Failed to create job scanner")
		return nil, err
	}
	f.logger.WithField("job_id", jobID).Debugln("Get: Created job scanner successfully")

	scannedJobs := 0
	for scanner.Scan() {
		scannedJobs++
		job, err := scanner.Job()
		if err != nil {
			// We can't decode the file, so we skip it. Likely corrupted.
			f.logger.WithError(err).WithFields(logrus.Fields{
				"job_id":       jobID,
				"scanned_jobs": scannedJobs,
			}).Warningln("Get: Error decoding job file, skipping")
			continue
		}

		f.logger.WithFields(logrus.Fields{
			"job_id":            jobID,
			"current_job_id":    job.ID,
			"current_job_state": job.State,
		}).Debugln("Get: Checking job")

		if job.ID == jobID {
			f.logger.WithFields(logrus.Fields{
				"job_id":          jobID,
				"job_state":       job.State.String(),
				"operation":       "Get",
				"fault_tolerance": true,
			}).Debugln("Found requested job")

			// Cache the job for future requests
			f.jobCache[jobID] = job
			f.logger.WithField("job_id", jobID).Debugln("Get: Cached job reference for future use")

			return job, nil
		}
	}

	f.logger.WithFields(logrus.Fields{
		"job_id":          jobID,
		"scanned_jobs":    scannedJobs,
		"operation":       "Get",
		"fault_tolerance": true,
	}).Debugln("Job not found")
	return nil, nil
}

func (f *jobFileStore) removeJob(job *common.Job) error {
	var errs []error

	filesToRemove := []string{f.filePath(job), f.filePathTmp(job)}
	f.logger.WithFields(logrus.Fields{
		"job_id": job.ID,
		"files":  filesToRemove,
	}).Debugln("removeJob: Attempting to remove job files")

	for _, file := range filesToRemove {
		f.logger.WithFields(logrus.Fields{
			"job_id": job.ID,
			"file":   file,
		}).Debugln("removeJob: Removing file")

		err := os.Remove(file)
		if err == nil {
			f.logger.WithFields(logrus.Fields{
				"job_id": job.ID,
				"file":   file,
			}).Debugln("removeJob: Successfully removed file")
			continue
		} else if os.IsNotExist(err) {
			f.logger.WithFields(logrus.Fields{
				"job_id": job.ID,
				"file":   file,
			}).Debugln("removeJob: File does not exist, skipping")
			continue
		}

		f.logger.WithError(err).WithFields(logrus.Fields{
			"job_id": job.ID,
			"file":   file,
		}).Warningln("removeJob: Failed to remove file")
		errs = append(errs, err)
	}

	if len(errs) > 0 {
		f.logger.WithFields(logrus.Fields{
			"job_id":      job.ID,
			"error_count": len(errs),
		}).Warningln("removeJob: Some files could not be removed")
	} else {
		f.logger.WithField("job_id", job.ID).Debugln("removeJob: All files removed successfully")
	}

	return errors.Join(errs...)
}

func (f *jobFileStore) filePath(job *common.Job) string {
	return filepath.Join(f.storePath, fmt.Sprintf("%v.state", job.ID))
}

func (f *jobFileStore) filePathTmp(job *common.Job) string {
	return f.filePath(job) + ".tmp"
}

type jobScanner interface {
	Scan() bool
	Job() (*common.Job, error)
}

// fileStoreJobScanner is a jobScanner implementation that scans files in a directory.
// It reads the files in the directory in order and decodes them into jobs.
// The files are sorted alphabetically. This way the regular file is read before the temp file and jobs are always processed in order.
// If the first one fails we will fall back to the temp file. Users of the scanner can decide what to do in case of an error.
type fileStoreJobScanner struct {
	decoder jobDecoder
	files   []string

	idx int
}

func newFileStoreJobScanner(storePath string, decoder jobDecoder) (*fileStoreJobScanner, error) {
	dirEntries, err := os.ReadDir(storePath)
	if err != nil {
		return nil, fmt.Errorf("job scanner reading store path: %w", err)
	}

	var files []string
	for _, dirEntry := range dirEntries {
		files = append(files, filepath.Join(storePath, dirEntry.Name()))
	}

	sort.Strings(files)

	return &fileStoreJobScanner{
		decoder: decoder,
		files:   files,
		idx:     -1,
	}, nil
}

func (f *fileStoreJobScanner) Scan() bool {
	f.idx++

	return f.idx < len(f.files)
}

func (f *fileStoreJobScanner) Job() (*common.Job, error) {
	file, err := os.OpenFile(f.files[f.idx], os.O_RDONLY, 0600)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	return f.decoder.Decode(file)
}

// validateStorePath validates a store path to prevent directory traversal attacks
// and ensure the path is safe to use.
func validateStorePath(path string) error {
	if err := validatePathNotEmpty(path); err != nil {
		return err
	}

	if err := validatePathTraversal(path); err != nil {
		return err
	}

	cleanPath := filepath.Clean(path)
	if err := validatePathAbsolute(cleanPath); err != nil {
		return err
	}

	if err := validatePathCharacters(path); err != nil {
		return err
	}

	return nil
}

func validatePathNotEmpty(path string) error {
	if path == "" {
		return errEmptyStorePath
	}
	return nil
}

func validatePathTraversal(path string) error {
	if strings.Contains(path, "..") {
		return fmt.Errorf("%w: path contains '..' traversal: %s", errInvalidStorePath, path)
	}
	return nil
}

func validatePathAbsolute(cleanPath string) error {
	if !filepath.IsAbs(cleanPath) {
		return fmt.Errorf("%w: path must be absolute: %s", errInvalidStorePath, cleanPath)
	}
	return nil
}

func validatePathCharacters(path string) error {
	for _, char := range path {
		if !isAllowedCharacter(char) {
			return fmt.Errorf("%w: path contains invalid character '%c': %s", errInvalidStorePath, char, path)
		}
	}
	return nil
}

func isAllowedCharacter(char rune) bool {
	switch {
	case char >= 'a' && char <= 'z':
		return true
	case char >= 'A' && char <= 'Z':
		return true
	case char >= '0' && char <= '9':
		return true
	case char == '/' || char == '-' || char == '_' || char == '.':
		return true
	case char == '$' || char == '{' || char == '}': // Allow variable syntax
		return true
	case runtime.GOOS == windowsOS && (char == ':' || char == '\\' || char == '~'): // Allow Windows path chars including 8.3 names
		return true
	default:
		return false
	}
}
