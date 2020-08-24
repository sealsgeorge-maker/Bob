package secrets

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestResolvingUnsupportedSecretErr_Error(t *testing.T) {
	err := NewResolvingUnsupportedSecretErr("test")
	assert.Equal(t, "trying to resolve unsupported secret: test", err.Error())
}

func TestResolvingUnsupportedSecretErr_Is(t *testing.T) {
	assert.True(
		t,
		errors.Is(
			NewResolvingUnsupportedSecretErr("expected"),
			NewResolvingUnsupportedSecretErr("expected"),
		),
	)
	assert.False(t, errors.Is(NewResolvingUnsupportedSecretErr("expected"), new(ResolvingUnsupportedSecretErr)))
	assert.False(t, errors.Is(NewResolvingUnsupportedSecretErr("expected"), assert.AnError))
}
