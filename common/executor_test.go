package common

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBuildErrorIs(t *testing.T) {
	basicErr := errors.New("basic operation failed")
	wrappedErr := fmt.Errorf("complex operation failed: %w", basicErr)

	tests := map[string]struct {
		err    error
		target error
		is     bool
	}{
		"two build errors": {
			err:    &BuildError{},
			target: &BuildError{},
			is:     true,
		},
		"basic inner error": {
			err:    &BuildError{Inner: basicErr},
			target: basicErr,
			is:     true,
		},
		"wrapped inner error against basic": {
			err:    &BuildError{Inner: wrappedErr},
			target: basicErr,
			is:     true,
		},
		"wrapped build err": {
			err:    fmt.Errorf("wrapped build error: %w", &BuildError{}),
			target: &BuildError{},
			is:     true,
		},
		"not matching errors": {
			err:    &BuildError{},
			target: errors.New("misterious error"),
			is:     false,
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			assert.Equal(t, tt.is, errors.Is(tt.err, tt.target))
		})
	}
}
