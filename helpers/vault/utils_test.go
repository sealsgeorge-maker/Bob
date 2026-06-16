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
		"nil error":                 {nil, false},
		"non-API error":             {assert.AnError, false},
		"unwrapped 400":             {newUnwrappedAPIResponseError(400, []string{"bad request"}), true},
		"unwrapped 401":             {newUnwrappedAPIResponseError(401, []string{"missing client token"}), true},
		"unwrapped 403":             {newUnwrappedAPIResponseError(403, []string{"permission denied"}), true},
		"unwrapped 404":             {newUnwrappedAPIResponseError(404, []string{"not found"}), false},
		"unwrapped 500":             {newUnwrappedAPIResponseError(500, []string{"internal"}), false},
		"unwrapped 503":             {newUnwrappedAPIResponseError(503, []string{"sealed"}), false},
		"wrapped unwrapped 403":     {fmt.Errorf("auth: %w", newUnwrappedAPIResponseError(403, []string{"permission denied"})), true},
		"raw api.ResponseError 403": {&api.ResponseError{StatusCode: 403, Errors: []string{"permission denied"}}, true},
		"raw api.ResponseError 500": {&api.ResponseError{StatusCode: 500, Errors: []string{"internal"}}, false},
		"wrapped api.ResponseError": {fmt.Errorf("auth: %w", &api.ResponseError{StatusCode: 401, Errors: []string{"x"}}), true},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			assert.Equal(t, tt.expected, IsUserAuthError(tt.err))
		})
	}
}
