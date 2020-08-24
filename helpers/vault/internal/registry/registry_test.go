package registry

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestErrFactoryAlreadyRegistered_Error(t *testing.T) {
	assert.Equal(
		t,
		`factory for engine "test-engine" already registered`,
		NewErrFactoryAlreadyRegistered("engine", "test-engine").Error(),
	)
}

func TestErrFactoryAlreadyRegistered_Is(t *testing.T) {
	assert.True(
		t,
		errors.Is(
			NewErrFactoryAlreadyRegistered("engine", "test-engine"),
			NewErrFactoryAlreadyRegistered("engine", "test-engine"),
		),
	)
	assert.False(
		t,
		errors.Is(
			NewErrFactoryAlreadyRegistered("engine", "test-engine"),
			new(ErrFactoryAlreadyRegistered),
		),
	)
	assert.False(
		t,
		errors.Is(NewErrFactoryAlreadyRegistered("engine", "test-engine"), assert.AnError),
	)
}

func TestErrFactoryNotRegistered_Error(t *testing.T) {
	assert.Equal(
		t,
		`factory for engine "test-engine" is not registered`,
		NewErrFactoryNotRegistered("engine", "test-engine").Error(),
	)
}

func TestErrFactoryNotRegistered_Is(t *testing.T) {
	assert.True(
		t,
		errors.Is(
			NewErrFactoryNotRegistered("engine", "test-engine"),
			NewErrFactoryNotRegistered("engine", "test-engine"),
		),
	)
	assert.False(
		t,
		errors.Is(
			NewErrFactoryNotRegistered("engine", "test-engine"),
			new(ErrFactoryNotRegistered),
		),
	)
	assert.False(
		t,
		errors.Is(NewErrFactoryNotRegistered("engine", "test-engine"), assert.AnError),
	)
}

type fakeEntry struct{}

func TestFactoryRegistry_Register(t *testing.T) {
	factoryName := "test-entry-1"

	tests := map[string]struct {
		secondFactoryName string
		expectedError     error
	}{
		"duplicate factory registration": {
			secondFactoryName: factoryName,
			expectedError:     new(ErrFactoryAlreadyRegistered),
		},
		"successful factory registration": {
			secondFactoryName: "test-entry-2",
			expectedError:     nil,
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			registry := New("fake entries factory")

			err := registry.Register(factoryName, fakeEntry{})
			require.NoError(t, err)

			err = registry.Register(tt.secondFactoryName, fakeEntry{})

			if tt.expectedError != nil {
				assert.True(t, errors.As(err, &tt.expectedError))
				return
			}
			assert.NoError(t, err)
		})
	}
}

func TestFactoryRegistry_Get(t *testing.T) {
	factoryName := "test-entry-1"
	entry := &fakeEntry{}

	registry := New("fake entries factory")

	err := registry.Register(factoryName, entry)
	require.NoError(t, err)

	tests := map[string]struct {
		factoryName   string
		expectedEntry *fakeEntry
		expectedError error
	}{
		"factory not found": {
			factoryName:   "test-entry-2",
			expectedError: new(ErrFactoryNotRegistered),
		},
		"factory found": {
			factoryName:   factoryName,
			expectedEntry: entry,
			expectedError: nil,
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			factory, err := registry.Get(tt.factoryName)
			if tt.expectedError != nil {
				assert.True(t, errors.As(err, &tt.expectedError))
				assert.Nil(t, factory)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.expectedEntry, factory)
		})
	}
}
