package schema

import (
	"os"
	"testing"
)

func TestOutputsCustomMethods(t *testing.T) {
	cases := []struct {
		name     string
		compact  string
		block    string
		wantSpec Spec
	}{{
		name:    "empty outputs",
		compact: `{"spec":{}}`,
		block:   `spec: {}`,
		wantSpec: Spec{
			Spec: &Signature{},
		},
	}, {
		name:    "outputs map",
		compact: `{"spec":{"outputs":{"name":{"type":"string"}}}}`,
		block: `
spec:
  outputs:
    name:
      type: string
`,
		wantSpec: Spec{
			Spec: &Signature{
				Outputs: &Outputs{
					"name": {
						Type: func() *OutputType { o := OutputType("string"); return &o }(),
					},
				},
			},
		},
	}, {
		name:    "delegate outputs",
		compact: `{"spec":{"outputs":"delegate"}}`,
		block: `
spec:
  outputs: delegate
`,
		wantSpec: Spec{
			Spec: &Signature{
				Outputs: "delegate",
			},
		},
	}}

	data, err := os.ReadFile("spec.json")
	if err != nil {
		panic(err)
	}
	specSchema := mustCompileString("spec.json", string(data))

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			check(t, []byte(tc.compact), tc.wantSpec, specSchema)
			check(t, []byte(tc.block), tc.wantSpec, specSchema)
		})
	}
}
