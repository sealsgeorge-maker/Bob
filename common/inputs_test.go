package common

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestJobInputs_ExpandValue(t *testing.T) {
	inputs := JobInputs{
		JobInput{Key: "first_name", Value: InputValue{Type: "string", Value: "Foo", Sensitive: false}},
		JobInput{Key: "last_name", Value: InputValue{Type: "string", Value: "Bar", Sensitive: false}},
	}

	value, err := inputs.ExpandValue("Hello ${{inputs.first_name}} ${{inputs.last_name}}, welcome!")
	require.NoError(t, err)
	require.Equal(t, "Hello Foo Bar, welcome!", value)
}

func TestJobInputs_Marshal(t *testing.T) {
	inputs := JobInputs{
		JobInput{
			Key: "username",
			Value: InputValue{
				Type:      "string",
				Value:     "fred",
				Sensitive: false,
			},
		},
		JobInput{
			Key: "password",
			Value: InputValue{
				Type:      "string",
				Value:     "123456",
				Sensitive: true,
			},
		},
		JobInput{
			Key: "age",
			Value: InputValue{
				Type:      "number",
				Value:     float64(1),
				Sensitive: false,
			},
		},
		JobInput{
			Key: "likes_spaghetti",
			Value: InputValue{
				Type:      "boolean",
				Value:     false,
				Sensitive: false,
			},
		},
		JobInput{
			Key: "friends",
			Value: InputValue{
				Type:      "array",
				Value:     []any{"bob", "sally"},
				Sensitive: false,
			},
		},
		JobInput{
			Key: "friends",
			Value: InputValue{
				Type: "struct",
				Value: map[string]any{
					"line1": "42 Wallaby Way",
					"line2": "Sydney",
				},
				Sensitive: false,
			},
		},
	}

	for _, input := range inputs {
		t.Run(input.Value.Type, func(t *testing.T) {
			marshalled, err := json.Marshal(input)
			require.NoError(t, err)
			fmt.Println(string(marshalled))

			inputCopy := JobInput{}
			err = json.Unmarshal(marshalled, &inputCopy)
			require.NoError(t, err)
			require.Equal(t, input, inputCopy)
		})
	}
}
