package common

import (
	"encoding/gob"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type JobFileStore struct {
	dir  string
	data []*jobFileEntry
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
		dir:  dir,
		data: data,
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

var once sync.Once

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

	once.Do(func() {
		go func() {
			for {
				time.Sleep(time.Second)
				fmt.Println("save", f.save(job))
			}
		}()
	})

	return nil
	//return f.save(job)
}

func (f *JobFileStore) save(job *Job) error {
	// TODO: queue and etc.
	filename := filepath.Join(f.dir, fmt.Sprintf("%v.state", job.ID))

	file, err := os.OpenFile(filename, os.O_CREATE|os.O_RDWR|os.O_TRUNC|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer file.Close()

	encoder := gob.NewEncoder(file)
	return encoder.Encode(job)
}

func (f *JobFileStore) Remove(jobID int64) error {
	return nil
}
