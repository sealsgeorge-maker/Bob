//go:build !integration

package helpers

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNewCacheArchiverCommand(t *testing.T) {
	cmd := NewCacheArchiverCommand()

	assert.Equal(t, cmd.Name, "cache-archiver")
	assert.Equal(t, cmd.Usage, "create and upload cache artifacts (internal)")
	assert.NotNil(t, cmd.Action)
	assert.Len(t, cmd.Flags, 17)
}
