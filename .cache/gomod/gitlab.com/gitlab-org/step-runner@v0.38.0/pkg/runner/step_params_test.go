package runner

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/proto"
)

func TestStepParams_InputsWithDefault(t *testing.T) {
	t.Run("uses actual input when available", func(t *testing.T) {
		actualValue, err := structpb.NewValue("actual-value")
		require.NoError(t, err)

		defaultValue, err := structpb.NewValue("default-value")
		require.NoError(t, err)

		params := NewStepParams(map[string]*structpb.Value{"input": actualValue}, NewEmptyEnvironment())

		specInputs := map[string]*proto.Spec_Content_Input{"input": {Default: defaultValue}}
		result := params.InputsWithDefault(specInputs)
		assert.Equal(t, actualValue, result["input"])
	})

	t.Run("uses default when actual input is missing", func(t *testing.T) {
		defaultValue, err := structpb.NewValue("default-value")
		require.NoError(t, err)

		params := NewStepParams(map[string]*structpb.Value{}, NewEmptyEnvironment())

		specInputs := map[string]*proto.Spec_Content_Input{"input": {Default: defaultValue}}
		result := params.InputsWithDefault(specInputs)
		assert.Equal(t, defaultValue, result["input"])
	})
}
