//go:build !integration

package instance

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInstanceEnvironmentKeyFields_ToFields(t *testing.T) {
	assert.Equal(t, url.Values{}, instanceEnvironmentKeyFields{}.toFields())
}

func TestParseInstanceEnvironmentKeyFields(t *testing.T) {
	for name, fields := range map[string]url.Values{
		"empty":     {},
		"nil":       nil,
		"populated": {"unrelated": []string{"value"}},
	} {
		t.Run(name, func(t *testing.T) {
			data, err := parseInstanceEnvironmentKeyFields(fields)
			require.NoError(t, err)
			assert.Equal(t, instanceEnvironmentKeyFields{}, data)
		})
	}
}
