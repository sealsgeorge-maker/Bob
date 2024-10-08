//go:build !integration

package common

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/gitlab-org/gitlab-runner/testutil"
)

var newTestFileStoreConfig = func(t *testing.T, mutate func(c *RunnerConfig)) *RunnerConfig {
	// replace unix and windows path separators
	pattern := strings.ReplaceAll(t.Name(), "/", "_")
	pattern = strings.ReplaceAll(pattern, "\\", "_")

	tmpDir, err := os.MkdirTemp("", pattern)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, os.RemoveAll(tmpDir))
	})

	c := &RunnerConfig{}
	c.Store = &StoreConfig{
		Name: StoreNameFile,
		File: &FileStore{
			Path: testutil.Ptr(tmpDir),
		},
	}

	if mutate != nil {
		mutate(c)
	}

	return c
}

var jobTestFile = func(job *Job) string {
	return fmt.Sprintf("%d.state", job.ID)
}

type testJobScanner struct {
	called atomic.Bool
	job    *Job
}

func (f *testJobScanner) Scan() bool {
	if f.called.Load() {
		return false
	}

	f.called.Store(true)
	return true
}

func (f *testJobScanner) Job() (*Job, string, error) {
	return f.job, jobTestFile(f.job), nil
}

func TestConcurrentFileJobStore(t *testing.T) {
	job := NewJob(&JobResponse{ID: 0})

	config := newTestFileStoreConfig(t, nil)

	sp, err := GetStoreProvider([]string{StoreNameFile}, config)
	require.NoError(t, err)

	store, err := sp.Get(config)
	require.NoError(t, err)

	s := store.(*JobFileStore)

	canResumeFilter := newMockJobFilter(t)
	canResumeFilter.On("Do", job).Return(true).Maybe()

	canDeleteFilter := newMockJobFilter(t)
	canDeleteFilter.On("Do", job).Return(true).Maybe()

	s.canResumeFilter = canResumeFilter
	s.canDeleteFilter = canDeleteFilter

	s.newJobScanner = func() (jobScanner, error) {
		return &testJobScanner{
			job: job,
		}, nil
	}

	var invoke = func(t *testing.T, parentWg *sync.WaitGroup, count int, fn func()) {
		defer parentWg.Done()

		var wg sync.WaitGroup
		for i := 0; i < count; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				require.NotPanics(t, fn)
			}()
		}

		wg.Wait()
	}

	fns := []func(){
		func() {
			_, _ = s.Request()
		},
		func() {
			_, _ = s.List()
		},
		func() {
			_ = s.Update(job)
		},
		func() {
			_ = s.Remove(job)
		},
	}

	var wg sync.WaitGroup
	for _, fn := range fns {
		wg.Add(1)
		go invoke(t, &wg, 500, fn)
	}

	wg.Wait()
}

func TestJobFileStore(t *testing.T) {
	var testErr = errors.New("err")

	var simpleTestFilter = func(t *testing.T, job *Job, condition bool) *mockJobFilter {
		filter := newMockJobFilter(t)
		filter.On("Do", job).Return(condition)
		return filter
	}

	tests := map[string]struct {
		mutateConfig   func(c *RunnerConfig)
		constructorErr error
		run            func(t *testing.T, s *JobFileStore)
	}{
		"nil path": {
			mutateConfig: func(c *RunnerConfig) {
				c.Store.File.Path = nil
			},
			constructorErr: errEmptyStorePath,
		},
		"empty path": {
			mutateConfig: func(c *RunnerConfig) {
				c.Store.File.Path = testutil.Ptr("")
			},
			constructorErr: errEmptyStorePath,
		},
		"nil config": {
			mutateConfig: func(c *RunnerConfig) {
				c.Store.File = nil
			},
			constructorErr: errEmptyStorePath,
		},
		"file path expanded": {
			mutateConfig: func(c *RunnerConfig) {
				c.Environment = []string{"value=test"}
				c.Store.File.Path = testutil.Ptr("test/$value")
			},
			run: func(t *testing.T, s *JobFileStore) {
				require.Equal(t, "test/test", s.storePath)
			},
		},
		"request job new scanner err": {
			run: func(t *testing.T, s *JobFileStore) {
				s.newJobScanner = func() (jobScanner, error) {
					return nil, testErr
				}

				job, err := s.Request()
				assert.ErrorIs(t, err, testErr)
				assert.Nil(t, job)
			},
		},
		"request job ignore err": {
			run: func(t *testing.T, s *JobFileStore) {
				s.newJobScanner = func() (jobScanner, error) {
					j := newMockJobScanner(t)
					j.On("Scan").Return(true).Once()
					j.On("Job").Return(nil, "", testErr).Once()
					j.On("Scan").Return(false).Once()

					return j, nil
				}

				job, err := s.Request()
				assert.NoError(t, err)
				assert.Nil(t, job)
			},
		},
		"request job": {
			run: func(t *testing.T, s *JobFileStore) {
				expectedJob := NewJob(nil)

				s.newJobScanner = func() (jobScanner, error) {
					j := newMockJobScanner(t)
					j.On("Scan").Return(true).Once()
					j.On("Job").Return(expectedJob, "", nil).Once()

					return j, nil
				}

				s.canResumeFilter = simpleTestFilter(t, expectedJob, true)

				job, err := s.Request()
				assert.NoError(t, err)
				assert.Equal(t, expectedJob, job)
			},
		},
		"request job doesn't pass filter": {
			run: func(t *testing.T, s *JobFileStore) {
				expectedJob := NewJob(nil)

				s.newJobScanner = func() (jobScanner, error) {
					j := newMockJobScanner(t)
					j.On("Scan").Return(true).Once()
					j.On("Scan").Return(false).Once()
					j.On("Job").Return(expectedJob, "", nil).Once()

					return j, nil
				}

				s.canResumeFilter = simpleTestFilter(t, expectedJob, false)

				job, err := s.Request()
				assert.NoError(t, err)
				assert.Nil(t, job)
			},
		},
		"list jobs new scanner err": {
			run: func(t *testing.T, s *JobFileStore) {
				s.newJobScanner = func() (jobScanner, error) {
					return nil, testErr
				}

				jobs, err := s.List()
				assert.ErrorIs(t, err, testErr)
				assert.Empty(t, jobs)
			},
		},
		"list jobs ignore err": {
			run: func(t *testing.T, s *JobFileStore) {
				s.newJobScanner = func() (jobScanner, error) {
					j := newMockJobScanner(t)
					j.On("Scan").Return(true).Once()
					j.On("Job").Return(nil, "", testErr).Once()
					j.On("Scan").Return(false).Once()

					return j, nil
				}

				jobs, err := s.List()
				assert.NoError(t, err)
				assert.Empty(t, jobs)
			},
		},
		"list jobs empty": {
			run: func(t *testing.T, s *JobFileStore) {
				s.newJobScanner = func() (jobScanner, error) {
					j := newMockJobScanner(t)
					j.On("Scan").Return(false).Once()

					return j, nil
				}

				jobs, err := s.List()
				assert.NoError(t, err)
				assert.Empty(t, jobs)
			},
		},
		"list jobs": {
			run: func(t *testing.T, s *JobFileStore) {
				expectedJob := NewJob(nil)

				s.newJobScanner = func() (jobScanner, error) {
					j := newMockJobScanner(t)
					j.On("Scan").Return(true).Once()
					j.On("Scan").Return(false).Once()
					j.On("Job").Return(expectedJob, "", nil).Once()

					return j, nil
				}

				jobs, err := s.List()
				assert.NoError(t, err)
				assert.Len(t, jobs, 1)
				assert.Equal(t, expectedJob, jobs[0])
			},
		},
		"update": {
			run: func(t *testing.T, s *JobFileStore) {
				job := NewJob(&JobResponse{ID: 0})

				c := NewMockJobCodec(t)
				c.On(
					"Encode",
					mock.AnythingOfType("*os.File"),
					mock.AnythingOfType("*common.Job"),
				).Return(nil).Run(func(args mock.Arguments) {
					w := args.Get(0).(io.Writer)
					_, err := fmt.Fprint(w, "job")
					require.NoError(t, err)
				}).Once()

				c.On(
					"Encode",
					mock.AnythingOfType("*os.File"),
					mock.AnythingOfType("*common.Job"),
				).Return(nil).Run(func(args mock.Arguments) {
					w := args.Get(0).(io.Writer)
					_, err := fmt.Fprint(w, "job1")
					require.NoError(t, err)
				}).Once()

				s.codec = c

				err := s.Update(job)
				require.NoError(t, err)

				entries, err := os.ReadDir(s.storePath)
				require.NoError(t, err)
				require.Len(t, entries, 1)

				file, err := os.ReadFile(filepath.Join(s.storePath, entries[0].Name()))
				require.NoError(t, err)
				require.Equal(t, "job", string(file))

				err = s.Update(job)
				require.NoError(t, err)

				file, err = os.ReadFile(filepath.Join(s.storePath, entries[0].Name()))
				require.NoError(t, err)
				require.Equal(t, "job1", string(file))
			},
		},
		"remove": {
			run: func(t *testing.T, s *JobFileStore) {
				job := NewJob(&JobResponse{ID: 0})

				err := os.WriteFile(s.filePath(job), []byte("job"), 0600)
				require.NoError(t, err)

				entries, err := os.ReadDir(s.storePath)
				require.NoError(t, err)
				require.Len(t, entries, 1)

				err = s.Remove(job)
				require.NoError(t, err)

				entries, err = os.ReadDir(s.storePath)
				require.NoError(t, err)
				require.Empty(t, entries)
			},
		},
		"remove not existing": {
			run: func(t *testing.T, s *JobFileStore) {
				job := NewJob(&JobResponse{ID: 0})

				err := s.Remove(job)
				require.NoError(t, err)
			},
		},
		"cleanup job on Request": {
			run: func(t *testing.T, s *JobFileStore) {
				job := NewJob(&JobResponse{ID: 0})

				s.newJobScanner = func() (jobScanner, error) {
					j := newMockJobScanner(t)
					j.On("Scan").Return(true).Once()
					j.On("Scan").Return(false).Once()
					j.On("Job").Return(job, jobTestFile(job), nil).Once()

					return j, nil
				}

				s.canDeleteFilter = simpleTestFilter(t, job, true)

				err := os.WriteFile(s.filePath(job), []byte("job"), 0600)
				require.NoError(t, err)

				requestedJob, err := s.Request()
				require.NoError(t, err)
				require.Nil(t, requestedJob)

				entries, err := os.ReadDir(s.storePath)
				require.NoError(t, err)
				require.Empty(t, entries)
			},
		},
		"skip invalid job on Request": {
			run: func(t *testing.T, s *JobFileStore) {
				job := NewJob(&JobResponse{ID: 0})

				s.newJobScanner = func() (jobScanner, error) {
					j := newMockJobScanner(t)
					j.On("Scan").Return(true).Once()
					j.On("Scan").Return(false).Once()
					j.On("Job").Return(nil, jobTestFile(job), errors.New("err")).Once()

					return j, nil
				}

				err := os.WriteFile(s.filePath(job), []byte("job"), 0600)
				require.NoError(t, err)

				requestedJob, err := s.Request()
				require.Nil(t, err)
				require.Nil(t, requestedJob)

				entries, err := os.ReadDir(s.storePath)
				require.Len(t, entries, 1)
			},
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			config := newTestFileStoreConfig(t, tt.mutateConfig)

			sp, err := GetStoreProvider([]string{StoreNameFile}, config)
			require.NoError(t, err)

			store, err := sp.Get(config)
			if tt.constructorErr != nil {
				require.ErrorIs(t, err, tt.constructorErr)
				return
			}

			if tt.run != nil {
				tt.run(t, store.(*JobFileStore))
			}
		})
	}
}
