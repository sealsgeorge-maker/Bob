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

func TestClassifyError(t *testing.T) {
	tests := map[string]struct {
		err      error
		expected Fault
	}{
		"nil error":                   {nil, FaultNone},
		"non-API error":               {assert.AnError, FaultNone},
		"400 is not attributed":       {newUnwrappedAPIResponseError(400, []string{"bad request"}), FaultNone},
		"401 is user fault":           {newUnwrappedAPIResponseError(401, []string{"missing client token"}), FaultUser},
		"403 is user fault":           {newUnwrappedAPIResponseError(403, []string{"permission denied"}), FaultUser},
		"404 is user fault":           {newUnwrappedAPIResponseError(404, []string{"not found"}), FaultUser},
		"429 is not attributed":       {newUnwrappedAPIResponseError(429, []string{"rate limited"}), FaultNone},
		"500 is server fault":         {newUnwrappedAPIResponseError(500, []string{"internal"}), FaultServer},
		"503 is server fault":         {newUnwrappedAPIResponseError(503, []string{"sealed"}), FaultServer},
		"wrapped 403 is user fault":   {fmt.Errorf("auth: %w", newUnwrappedAPIResponseError(403, []string{"permission denied"})), FaultUser},
		"raw api 403 is user fault":   {&api.ResponseError{StatusCode: 403, Errors: []string{"permission denied"}}, FaultUser},
		"raw api 404 is user fault":   {&api.ResponseError{StatusCode: 404, Errors: []string{"not found"}}, FaultUser},
		"raw api 502 is server fault": {&api.ResponseError{StatusCode: 502, Errors: []string{"bad gateway"}}, FaultServer},
		"wrapped raw api 401":         {fmt.Errorf("auth: %w", &api.ResponseError{StatusCode: 401, Errors: []string{"x"}}), FaultUser},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			assert.Equal(t, tt.expected, ClassifyError(tt.err))
		})
	}
}
