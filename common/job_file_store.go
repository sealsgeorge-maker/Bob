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
	dataMutex sync.Mutex

	dir       string
	data      []*jobFileEntry
	debouncer *debounce.Debouncer
}

type jobFileEntry struct {
	Job *Job

	file string
}

func NewJobFileStore(dir string) (*JobFileStore, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}

	data, err := loadData(dir)
	if err != nil {
		return nil, err
	}

	return &JobFileStore{
		dir:       dir,
		data:      data,
		debouncer: debounce.New(5*time.Second, 3),
	}, nil
}

func loadData(dir string) ([]*jobFileEntry, error) {
	dirEntries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	var entries []*jobFileEntry
	for _, dirEntry := range dirEntries {
		if dirEntry.IsDir() {
			continue
		}

		file := filepath.Join(dir, dirEntry.Name())
		entry, err := decodeJob(file)
		if err != nil {
			_ = os.Remove(file)
			return nil, err
		}

		entries = append(entries, entry)
	}

	return entries, nil
}

func decodeJob(file string) (*jobFileEntry, error) {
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

	return &jobFileEntry{
		Job:  job,
		file: file,
	}, nil
}

func (f *JobFileStore) Request() (*Job, error) {
	f.dataMutex.Lock()
	defer f.dataMutex.Unlock()

	// TODO: move this to the memory store
	for _, entry := range f.data {
		running := entry.Job.State.GetBuildState() == BuildRunRuntimeRunning
		healthCheckIsTooOld := time.Since(entry.Job.State.GetHealthCheckAt()) > 30*time.Second
		if running && healthCheckIsTooOld {
			if err := f.Update(entry.Job, JobStoreUpdate{update: JobStoreUpdateResume}); err != nil {
				return nil, err
			}

			return entry.Job, nil
		}
	}

	return nil, nil
}

func (f *JobFileStore) Update(job *Job, update JobStoreUpdate) error {
	// TODO: move this to memory store too
	switch update.update {
	case JobStoreUpdateHealth:
		job.State.UpdateHealth()
	case JobStoreUpdateState:
		job.State.SetBuildState(update.state)
	case JobStoreUpdateTrace:
		job.State.SetSentTrace(update.sentTrace)
	case JobStoreUpdateResume:
		job.State.Resume()
	}

	return f.debouncer.Do(func() error {
		fmt.Println("Saving file")
		return f.save(job)
	})
}

func (f *JobFileStore) save(job *Job) error {
	filename := filepath.Join(f.dir, fmt.Sprintf("%v.state", job.ID))

	file, err := os.OpenFile(filename, os.O_CREATE|os.O_RDWR|os.O_TRUNC|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer file.Close()

	encoder := gob.NewEncoder(file)
	return encoder.Encode(job)
}

func (f *JobFileStore) Remove(job *Job) error {
	f.dataMutex.Lock()
	defer f.dataMutex.Unlock()

	for i, entry := range f.data {
		if entry.Job.ID == job.ID {
			f.data = append(f.data[:i], f.data[i+1:]...)
			return os.Remove(entry.file)
		}
	}

	return nil
}
