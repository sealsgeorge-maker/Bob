//go:build !integration

package autoscaler

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAutoscalerEnvironmentKeyFields_ToFields(t *testing.T) {
	data := autoscalerEnvironmentKeyFields{acquisitionKey: "abc"}
	got := data.toFields()
	assert.Equal(t, url.Values{"acquisition-key": []string{"abc"}}, got)
}

func TestParseAutoscalerEnvironmentKeyFields_HappyPath(t *testing.T) {
	input := url.Values{
		"acquisition-key": []string{"abc"},
		"container-id":    []string{"xyz"},
	}

	data, executorFields, err := parseAutoscalerEnvironmentKeyFields(input)
	require.NoError(t, err)

	assert.Equal(t, "abc", data.acquisitionKey)
	assert.Equal(t, url.Values{"container-id": []string{"xyz"}}, executorFields)
	assert.NotContains(t, executorFields, "acquisition-key")
}

func TestParseAutoscalerEnvironmentKeyFields_ReturnedFieldsAreFreshMap(t *testing.T) {
	input := url.Values{
		"acquisition-key": []string{"abc"},
		"container-id":    []string{"xyz"},
	}

	_, executorFields, err := parseAutoscalerEnvironmentKeyFields(input)
	require.NoError(t, err)

	// Mutating the returned bag must not affect the input.
	executorFields.Set("container-id", "mutated")
	executorFields.Set("new-key", "new-value")

	assert.Equal(t, "xyz", input.Get("container-id"), "input container-id should be unchanged")
	assert.Empty(t, input.Get("new-key"), "input must not gain new-key from mutation of returned bag")
}

func TestParseAutoscalerEnvironmentKeyFields_MissingAcquisitionKey(t *testing.T) {
	_, _, err := parseAutoscalerEnvironmentKeyFields(url.Values{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "acquisition-key is required")
}

func TestParseAutoscalerEnvironmentKeyFields_EmptyAcquisitionKey(t *testing.T) {
	input := url.Values{"acquisition-key": []string{""}}
	_, _, err := parseAutoscalerEnvironmentKeyFields(input)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "acquisition-key is required")
}

// TestParseAutoscalerEnvironmentKeyFields_PreservesMultiValueFields locks in
// that multi-value executor fields survive the split intact.
func TestParseAutoscalerEnvironmentKeyFields_PreservesMultiValueFields(t *testing.T) {
	input := url.Values{
		"acquisition-key": []string{"k"},
		"x":               []string{"a", "b"},
	}

	_, executorFields, err := parseAutoscalerEnvironmentKeyFields(input)
	require.NoError(t, err)

	assert.Equal(t, []string{"a", "b"}, executorFields["x"])
}
