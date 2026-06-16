//go:build !integration

package vault

import (
	"fmt"
	"testing"

	"github.com/openbao/openbao/api/v2"
	"github.com/stretchr/testify/assert"
)

func TestUnwrapAPIResponseError(t *testing.T) {
	tests := map[string]struct {
		err           error
		expectedError error
	}{
		"nil error": {
			err:           nil,
			expectedError: nil,
		},
		"non-API error": {
			err:           assert.AnError,
			expectedError: assert.AnError,
		},
		"API error": {
			err:           &api.ResponseError{StatusCode: -1, Errors: []string{"test1", "test2"}},
			expectedError: new(unwrappedAPIResponseError),
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			err := unwrapAPIResponseError(tt.err)
			if tt.expectedError != nil {
				assert.ErrorAs(t, err, &tt.expectedError)
				return
			}

			assert.NoError(t, err)
		})
	}
}

func TestUnwrappedAPIResponseError_Error(t *testing.T) {
	err := newUnwrappedAPIResponseError(-1, []string{"test1", "test2"})
	assert.Equal(t, "api error: status code -1: test1, test2", err.Error())
}

func TestUnwrappedAPIResponseError_Is(t *testing.T) {
	assert.ErrorIs(
		t,
		newUnwrappedAPIResponseError(-1, []string{"test1", "test2"}),
		newUnwrappedAPIResponseError(-1, []string{"test1", "test2"}),
	)
	assert.NotErrorIs(
		t,
		newUnwrappedAPIResponseError(-1, []string{"test1", "test2"}), new(unwrappedAPIResponseError),
	)
	assert.NotErrorIs(t, newUnwrappedAPIResponseError(-1, []string{"test1", "test2"}), assert.AnError)
}

func TestIsUserAuthError(t *testing.T) {
	tests := map[string]struct {
		err      error
		expected bool
	}{
		"nil error":        {nil, false},
		"non-API error":    {assert.AnError, false},
		"400 bad request":  {newUnwrappedAPIResponseError(400, []string{"bad request"}), true},
		"401 unauthorized": {newUnwrappedAPIResponseError(401, []string{"missing client token"}), true},
		"403 forbidden":    {newUnwrappedAPIResponseError(403, []string{"permission denied"}), true},
		"404 not found":    {newUnwrappedAPIResponseError(404, []string{"not found"}), false},
		"500 server error": {newUnwrappedAPIResponseError(500, []string{"internal"}), false},
		"503 unavailable":  {newUnwrappedAPIResponseError(503, []string{"sealed"}), false},
		"wrapped 403":      {fmt.Errorf("authenticating: %w", newUnwrappedAPIResponseError(403, []string{"permission denied"})), true},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			assert.Equal(t, tt.expected, IsUserAuthError(tt.err))
		})
	}
}
