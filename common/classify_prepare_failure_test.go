//go:build !integration

package common

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
)

func TestClassifyPrepareEnvironmentFailure(t *testing.T) {
	tests := map[string]struct {
		msg            string
		expectedReason spec.JobFailureReason
	}{
		"malformed environment variable from daemon": {
			msg:            `prepare environment: Error response from daemon: invalid environment variable: =/builds/gold-trial1/test.tmp (docker.go:898)`,
			expectedReason: ConfigurationError,
		},
		"malformed environment variable - different casing": {
			msg:            `Invalid Environment Variable: FOO`,
			expectedReason: ConfigurationError,
		},
		"unreachable docker daemon stays system failure": {
			msg:            `prepare environment: Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?`,
			expectedReason: RunnerSystemFailure,
		},
		"generic prepare error stays system failure": {
			msg:            `prepare environment: something went wrong`,
			expectedReason: RunnerSystemFailure,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tt.expectedReason, classifyPrepareEnvironmentFailure(tt.msg))
		})
	}
}

func TestWrapPrepareEnvironmentError(t *testing.T) {
	t.Run("known user-environment cause becomes ConfigurationError", func(t *testing.T) {
		err := fmt.Errorf("prepare environment: Error response from daemon: invalid environment variable: =/builds/foo.tmp")

		wrapped := wrapPrepareEnvironmentError(err)

		var buildErr *BuildError
		assert.ErrorAs(t, wrapped, &buildErr)
		assert.Equal(t, ConfigurationError, buildErr.FailureReason)
		assert.ErrorIs(t, wrapped, err)
	})

	t.Run("unclassified failure stays untagged", func(t *testing.T) {
		err := fmt.Errorf("prepare environment: something went wrong")

		wrapped := wrapPrepareEnvironmentError(err)

		var buildErr *BuildError
		assert.False(t, errors.As(wrapped, &buildErr))
		assert.Equal(t, err, wrapped)
	})

	t.Run("existing BuildError is preserved", func(t *testing.T) {
		inner := &BuildError{FailureReason: RunnerSystemFailure, Inner: errors.New("daemon down")}
		err := fmt.Errorf("prepare environment: %w", inner)

		wrapped := wrapPrepareEnvironmentError(err)

		assert.Equal(t, err, wrapped)
		var buildErr *BuildError
		assert.ErrorAs(t, wrapped, &buildErr)
		assert.Equal(t, RunnerSystemFailure, buildErr.FailureReason)
	})
}
