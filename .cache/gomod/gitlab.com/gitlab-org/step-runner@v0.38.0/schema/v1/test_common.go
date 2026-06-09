package schema

import (
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func check[T any](
	t *testing.T,
	data []byte,
	want T,
	schema *jsonschema.Schema,
) {
	t.Helper()

	// Unmarshal
	v := new(T)
	err := yaml.Unmarshal(data, v)
	require.NoError(t, err)
	require.Equal(t, want, *v)

	// Marshal and unmarshal again to verify round-trip stability
	roundTripData, err := yaml.Marshal(v)
	require.NoError(t, err)
	roundTripV := new(T)
	err = yaml.Unmarshal(roundTripData, roundTripV)
	require.NoError(t, err)
	require.Equal(t, want, *roundTripV)

	// Validate against schema
	stepsData, err := yaml.Marshal(want)
	require.NoError(t, err)
	var untyped any
	err = yaml.Unmarshal(stepsData, &untyped)
	require.NoError(t, err)
	require.NoError(t, schema.Validate(untyped))
}
