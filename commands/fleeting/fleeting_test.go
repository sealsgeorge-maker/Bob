//go:build !integration

package fleeting

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNewFleetingCommand(t *testing.T) {
	cmd := NewFleetingCommand()

	assert.Equal(t, "fleeting", cmd.Name)
	assert.Equal(t, "manage fleeting plugins", cmd.Usage)
	assert.Len(t, cmd.Flags, 1)
	assert.Len(t, cmd.Subcommands, 3)
	assert.Equal(t, "install", cmd.Subcommands[0].Name)
	assert.NotNil(t, cmd.Subcommands[0].Action)
	assert.Equal(t, "list", cmd.Subcommands[1].Name)
	assert.NotNil(t, cmd.Subcommands[1].Action)
	assert.Equal(t, "login", cmd.Subcommands[2].Name)
	assert.NotNil(t, cmd.Subcommands[2].Action)
}
