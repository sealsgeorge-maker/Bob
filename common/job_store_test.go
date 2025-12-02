//go:build !integration

package common

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompoundStoreProvider_Get(t *testing.T) {
	tests := map[string]struct {
		setupProviders func() []JobStoreProvider
		storeConfig    *StoreConfig
		expectedStore  JobStore
		expectedError  string
		validateResult func(*testing.T, JobStore)
	}{
		"nil store config returns NoopJobStore": {
			setupProviders: func() []JobStoreProvider {
				// Provider doesn't need any setup because Get returns early
				// without calling Name() when store config is nil
				provider := NewMockJobStoreProvider(t)
				return []JobStoreProvider{provider}
			},
			storeConfig:   nil,
			expectedStore: NoopJobStore{},
		},
		"empty store name returns NoopJobStore": {
			setupProviders: func() []JobStoreProvider {
				// Provider doesn't need any setup because Get returns early
				// without calling Name() when store name is empty
				provider := NewMockJobStoreProvider(t)
				return []JobStoreProvider{provider}
			},
			storeConfig:   &StoreConfig{Name: ""},
			expectedStore: NoopJobStore{},
		},
		"matching provider name returns correct store": {
			setupProviders: func() []JobStoreProvider {
				fileProvider := NewMockJobStoreProvider(t)
				fileProvider.On("Name").Return("file")
				fileProvider.On("Get", &RunnerConfig{
					RunnerSettings: RunnerSettings{
						Executor: "shell",
						Store:    &StoreConfig{Name: "file"},
					},
				}).Return(&NoopJobStore{}, nil)

				// Note: redisProvider's Name() won't be called because
				// fileProvider matches first and Get returns immediately
				redisProvider := NewMockJobStoreProvider(t)

				return []JobStoreProvider{fileProvider, redisProvider}
			},
			storeConfig: &StoreConfig{Name: "file"},
			validateResult: func(t *testing.T, store JobStore) {
				assert.NotNil(t, store)
				_, ok := store.(*NoopJobStore)
				assert.True(t, ok, "expected NoopJobStore")
			},
		},
		"non-matching provider name returns error": {
			setupProviders: func() []JobStoreProvider {
				provider := NewMockJobStoreProvider(t)
				provider.On("Name").Return("file")
				return []JobStoreProvider{provider}
			},
			storeConfig:   &StoreConfig{Name: "redis"},
			expectedError: `store "redis" is not supported by executor "shell"`,
		},
		"multiple providers routes to correct one": {
			setupProviders: func() []JobStoreProvider {
				fileProvider := NewMockJobStoreProvider(t)
				fileProvider.On("Name").Return("file")

				redisProvider := NewMockJobStoreProvider(t)
				redisProvider.On("Name").Return("redis")
				redisProvider.On("Get", &RunnerConfig{
					RunnerSettings: RunnerSettings{
						Executor: "shell",
						Store:    &StoreConfig{Name: "redis"},
					},
				}).Return(&NoopJobStore{}, nil)

				// Note: memoryProvider's Name() won't be called because
				// redisProvider matches and Get returns immediately
				memoryProvider := NewMockJobStoreProvider(t)

				return []JobStoreProvider{fileProvider, redisProvider, memoryProvider}
			},
			storeConfig: &StoreConfig{Name: "redis"},
			validateResult: func(t *testing.T, store JobStore) {
				assert.NotNil(t, store)
			},
		},
		"provider returns error": {
			setupProviders: func() []JobStoreProvider {
				provider := NewMockJobStoreProvider(t)
				provider.On("Name").Return("file")
				provider.On("Get", &RunnerConfig{
					RunnerSettings: RunnerSettings{
						Executor: "shell",
						Store:    &StoreConfig{Name: "file"},
					},
				}).Return(nil, errors.New("store initialization failed"))
				return []JobStoreProvider{provider}
			},
			storeConfig:   &StoreConfig{Name: "file"},
			expectedError: "store initialization failed",
		},
		"empty providers list with store config returns error": {
			setupProviders: func() []JobStoreProvider {
				return []JobStoreProvider{}
			},
			storeConfig:   &StoreConfig{Name: "file"},
			expectedError: `store "file" is not supported by executor "shell"`,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			providers := tt.setupProviders()
			provider := NewCompoundStoreProvider(providers...)

			config := &RunnerConfig{
				RunnerSettings: RunnerSettings{
					Executor: "shell",
					Store:    tt.storeConfig,
				},
			}

			store, err := provider.Get(config)

			if tt.expectedError != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.expectedError)
				assert.Nil(t, store)
			} else {
				require.NoError(t, err)
				assert.NotNil(t, store)

				if tt.validateResult != nil {
					tt.validateResult(t, store)
				} else if tt.expectedStore != nil {
					assert.Equal(t, tt.expectedStore, store)
				}
			}
		})
	}
}

func TestCompoundStoreProvider_Name(t *testing.T) {
	provider := NewCompoundStoreProvider()
	assert.Equal(t, "unused", provider.Name())
}

func TestNoopJobStore_Request(t *testing.T) {
	store := NoopJobStore{}
	job, err := store.Request()
	require.NoError(t, err)
	assert.Nil(t, job)
}

func TestNoopJobStore_List(t *testing.T) {
	store := NoopJobStore{}
	jobs, err := store.List()
	require.NoError(t, err)
	assert.Nil(t, jobs)
}

func TestNoopJobStore_Update(t *testing.T) {
	store := NoopJobStore{}
	job := NewJob(&JobResponse{ID: 1})
	err := store.Update(job)
	require.NoError(t, err)
}

func TestNoopJobStore_Remove(t *testing.T) {
	store := NoopJobStore{}
	job := NewJob(&JobResponse{ID: 1})
	err := store.Remove(job)
	require.NoError(t, err)
}

func TestNoopJobStore_Get(t *testing.T) {
	store := NoopJobStore{}
	job, err := store.Get(123)
	require.NoError(t, err)
	assert.Nil(t, job)
}

func TestJobStoreUpdate(t *testing.T) {
	tests := map[string]struct {
		updateType JobStoreUpdateType
		sentTrace  int64
	}{
		"health update": {
			updateType: JobStoreUpdateHealth,
			sentTrace:  0,
		},
		"remove update": {
			updateType: JobStoreUpdateRemove,
			sentTrace:  0,
		},
		"trace update": {
			updateType: JobStoreUpdateTrace,
			sentTrace:  1024,
		},
		"resume update": {
			updateType: JobStoreUpdateResume,
			sentTrace:  512,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			update := JobStoreUpdate{
				ev:        tt.updateType,
				sentTrace: tt.sentTrace,
			}

			assert.Equal(t, tt.updateType, update.ev)
			assert.Equal(t, tt.sentTrace, update.sentTrace)
		})
	}
}

func TestJobStoreUpdateType_Constants(t *testing.T) {
	// Verify that the constants have the expected values
	assert.Equal(t, JobStoreUpdateType("health"), JobStoreUpdateHealth)
	assert.Equal(t, JobStoreUpdateType("remove"), JobStoreUpdateRemove)
	assert.Equal(t, JobStoreUpdateType("trace"), JobStoreUpdateTrace)
	assert.Equal(t, JobStoreUpdateType("resume"), JobStoreUpdateResume)
}
