//go:build !integration

package vaulterr

import (
	"errors"
	"fmt"
	"testing"

	"github.com/openbao/openbao/api/v2"
	"github.com/stretchr/testify/assert"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
)

func TestClassify(t *testing.T) {
	tests := map[string]struct {
		err error
		// expectedReason is the FailureReason of the resulting *common.BuildError,
		// or "" if the error should be returned unchanged (no BuildError).
		expectedReason spec.JobFailureReason
	}{
		"nil error": {
			err:            nil,
			expectedReason: "",
		},
		"non-vault error is unchanged": {
			err:            assert.AnError,
			expectedReason: "",
		},
		"400 is unchanged": {
			err:            &api.ResponseError{StatusCode: 400, Errors: []string{"bad request"}},
			expectedReason: "",
		},
		"401 is configuration error": {
			err:            &api.ResponseError{StatusCode: 401, Errors: []string{"missing token"}},
			expectedReason: common.ConfigurationError,
		},
		"403 is configuration error": {
			err:            &api.ResponseError{StatusCode: 403, Errors: []string{"permission denied"}},
			expectedReason: common.ConfigurationError,
		},
		"404 is configuration error": {
			err:            &api.ResponseError{StatusCode: 404, Errors: []string{"not found"}},
			expectedReason: common.ConfigurationError,
		},
		"500 is external dependency failure": {
			err:            &api.ResponseError{StatusCode: 500, Errors: []string{"internal"}},
			expectedReason: common.RunnerExternalDependencyFailure,
		},
		"503 is external dependency failure": {
			err:            &api.ResponseError{StatusCode: 503, Errors: []string{"sealed"}},
			expectedReason: common.RunnerExternalDependencyFailure,
		},
		"wrapped 403 is configuration error": {
			err:            fmt.Errorf("auth: %w", &api.ResponseError{StatusCode: 403, Errors: []string{"x"}}),
			expectedReason: common.ConfigurationError,
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			out := Classify(tt.err)

			if tt.err == nil {
				assert.NoError(t, out)
				return
			}

			var buildErr *common.BuildError
			if tt.expectedReason != "" {
				assert.True(t, errors.As(out, &buildErr), "expected *common.BuildError, got %T", out)
				assert.Equal(t, tt.expectedReason, buildErr.FailureReason)
				assert.ErrorIs(t, out, tt.err, "BuildError must wrap the original error")
			} else {
				assert.False(t, errors.As(out, &buildErr), "must not wrap in BuildError")
				assert.Equal(t, tt.err, out)
			}
		})
	}
}
