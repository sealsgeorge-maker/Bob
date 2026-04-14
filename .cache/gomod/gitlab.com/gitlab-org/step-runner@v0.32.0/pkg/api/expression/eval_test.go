package expression

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/gitlab-org/moa"
	"gitlab.com/gitlab-org/moa/value"
)

func TestEvaluator_Eval(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name                   string
		inputs                 []Input
		text                   string
		expectedEvaluatedValue value.Value
		expectedError          string
	}{
		{
			name:                   "no inputs given, no inputs to evaluate",
			inputs:                 nil,
			text:                   "any text without inputs",
			expectedEvaluatedValue: value.String("any text without inputs"),
		},
		{
			name:          "no inputs given, input to evaluate",
			inputs:        nil,
			text:          "any text with any input: ${{ job.inputs.foobar }}",
			expectedError: `[39:46] evaluating expression failed at ".foobar": attribute not found`,
		},
		{
			name: "input given, missing input to evaluate",
			inputs: []Input{
				{
					Key:   "somekey",
					Value: value.Number(42),
				},
			},
			text:          "any text with any missing input: ${{ job.inputs.anotherkey }}",
			expectedError: `[47:58] evaluating expression failed at ".anotherkey": attribute not found`,
		},
		{
			name: "input given, one existing and one missing input to evaluate",
			inputs: []Input{
				{
					Key:   "somekey",
					Value: value.String("some-value"),
				},
			},
			text:          "any text with any missing input: ${{ job.inputs.somekey }}, ${{ job.inputs.anotherkey }}",
			expectedError: `[74:85] evaluating expression failed at ".anotherkey": attribute not found`,
		},
		{
			name: "input given, existing input to evaluate",
			inputs: []Input{
				{
					Key:   "somekey",
					Value: value.String("some-value"),
				},
			},
			text:                   "any text with any existing input: ${{ job.inputs.somekey }}",
			expectedEvaluatedValue: value.String("any text with any existing input: some-value"),
		},
		{
			name: "non-string input given, converts to string automatically",
			inputs: []Input{
				{
					Key:   "somekey",
					Value: value.Number(42),
				},
			},
			text:                   "any non-string input converts to string: ${{ job.inputs.somekey }}",
			expectedEvaluatedValue: value.String("any non-string input converts to string: 42"),
		},
		{
			name: "non-string input given, input casted to string to evaluate",
			inputs: []Input{
				{
					Key:   "somekey",
					Value: value.Number(42),
				},
			},
			text:                   "any text with any existing non-string casted input: ${{ str(job.inputs.somekey) }}",
			expectedEvaluatedValue: value.String("any text with any existing non-string casted input: 42"),
		},
		{
			name: "multiple inputs given, multiple inputs to evaluate",
			inputs: []Input{
				{
					Key:   "somekey",
					Value: value.Number(42),
				},
				{
					Key:   "anotherkey",
					Value: value.String("some-value"),
				},
			},
			text:                   "any text with multiple inputs: ${{ str(job.inputs.somekey) }} and ${{ job.inputs.anotherkey }}",
			expectedEvaluatedValue: value.String("any text with multiple inputs: 42 and some-value"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			inputsMap := newInputsMap(t, tt.inputs)
			e, err := NewEvaluator(inputsMap)
			require.NoError(t, err)
			expr, err := moa.ParseTemplate(tt.text)
			require.NoError(t, err)

			actualEvaluatedValue, err := e.Eval(tt.text, expr)

			if tt.expectedError == "" {
				require.NoError(t, err)
				assert.Equal(t, tt.expectedEvaluatedValue, actualEvaluatedValue)
			} else {
				assert.EqualError(t, err, tt.expectedError)
				et := &EvalError{}
				assert.ErrorAs(t, err, &et)
				assert.Zero(t, actualEvaluatedValue)
			}
		})
	}
}

func TestEvaluator_Eval_SensitiveInputs(t *testing.T) {
	t.Parallel()

	inputsMap := newInputsMap(t,
		[]Input{
			{
				Key:   "non_sensitive_input",
				Value: value.String("some"),
			},
			{
				Key:   "sensitive_input",
				Value: value.String("secret").WithMarks(Sensitive),
			},
		},
	)
	e, err := NewEvaluator(inputsMap)
	require.NoError(t, err)

	text := "text with sensitive input ${{ job.inputs.non_sensitive_input }} and ${{ job.inputs.sensitive_input }}"
	expr, err := moa.ParseTemplate(text)
	require.NoError(t, err)
	actualEvaluatedValue, err := e.Eval(text, expr)
	require.NoError(t, err)

	assert.Equal(t, "text with sensitive input some and secret", actualEvaluatedValue.String())
	assert.True(t, actualEvaluatedValue.HasMarks(Sensitive))
}

func newInputsMap(t *testing.T, inputs []Input) value.Value {
	t.Helper()

	kv := make([]value.Value, 0, 2*len(inputs))
	for _, input := range inputs {
		kv = append(kv, value.String(input.Key), input.Value)
	}

	inputsMap, err := value.NewMap(kv...)
	require.NoError(t, err)

	return inputsMap
}
