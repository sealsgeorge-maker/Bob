package schema

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSpecValidate(t *testing.T) {
	inputType := func(s InputType) *InputType { return &s }
	outputType := func(s OutputType) *OutputType { return &s }

	cases := []struct {
		name    string
		spec    Spec
		wantErr string
	}{{
		name: "nil signature",
		spec: Spec{},
	}, {
		name: "valid inputs",
		spec: Spec{Spec: &Signature{
			Inputs: map[string]Input{
				"my_input": {Type: inputType(InputTypeString)},
			},
		}},
	}, {
		name:    "invalid input name",
		spec:    Spec{Spec: &Signature{Inputs: map[string]Input{"1bad": {}}}},
		wantErr: `input name "1bad": invalid identifier`,
	}, {
		name: "invalid input type",
		spec: Spec{Spec: &Signature{
			Inputs: map[string]Input{
				"ok": {Type: inputType("not_a_type")},
			},
		}},
		wantErr: `input "ok": invalid type "not_a_type"`,
	}, {
		name: "outputs delegate string",
		spec: Spec{Spec: &Signature{Outputs: "delegate"}},
	}, {
		name:    "outputs invalid string",
		spec:    Spec{Spec: &Signature{Outputs: "something_else"}},
		wantErr: `outputs: invalid value "something_else", must be "delegate"`,
	}, {
		name: "outputs map valid",
		spec: Spec{Spec: &Signature{
			Outputs: &Outputs{
				"my_output": {Type: outputType(OutputTypeString)},
			},
		}},
	}, {
		name: "invalid output name",
		spec: Spec{Spec: &Signature{
			Outputs: &Outputs{
				"bad-name": {Type: outputType(OutputTypeString)},
			},
		}},
		wantErr: `output name "bad-name": invalid identifier`,
	}, {
		name: "invalid output type",
		spec: Spec{Spec: &Signature{
			Outputs: &Outputs{
				"ok": {Type: outputType("not_a_type")},
			},
		}},
		wantErr: `output "ok": invalid type "not_a_type"`,
	}, {
		name: "valid full spec",
		spec: Spec{Spec: &Signature{
			Inputs: map[string]Input{
				"name": {Type: inputType(InputTypeString)},
				"age":  {Type: inputType(InputTypeNumber)},
			},
			Outputs: &Outputs{
				"result": {Type: outputType(OutputTypeString)},
			},
		}},
	}}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.spec.validate()
			if tc.wantErr != "" {
				require.EqualError(t, err, tc.wantErr)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
