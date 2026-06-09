package schema

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
	"google.golang.org/protobuf/encoding/protojson"
	protobuf "google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"gitlab.com/gitlab-org/step-runner/proto"
)

func TestCompile(t *testing.T) {
	cases := []struct {
		name         string
		steps        string
		wantCompiled string
		wantErr      bool
	}{{
		name: "spec is optional",
		steps: `
{}
---
run:
- name: my_step
  script: echo hello world
`,
		wantCompiled: `
spec:
    inputs: {}
    output_method: "outputs"
---
type: steps
steps:
    - name: my_step
      step:
          protocol: function
          path: [ "script" ]
      inputs:
          script: echo hello world
          parent_export_file: ${{ export_file }}
`,
	}, {
		name: "simple case",
		steps: `
spec:
    inputs:
        name:
            type: string
---
exec:
    command:
        - echo
        - ${{inputs.name}}
`,
		wantCompiled: `
spec:
    inputs:
        name:
            type: string
    output_method: "outputs"
---
type: exec
exec:
    command:
        - echo
        - ${{inputs.name}}
`,
	}, {
		name: "step script keyword compiles to a single step",
		steps: `
spec:
---
run:
  - name: my_special_script_name
    script: echo hello world
`,
		wantCompiled: `
spec:
    inputs: {}
    output_method: "outputs"
---
type: steps
steps:
    - name: my_special_script_name
      step:
          protocol: function
          path: [ "script" ]
      inputs:
          script: echo hello world
          parent_export_file: ${{ export_file }}
`,
	}, {
		name: "complex type: exec",
		steps: `
spec:
    inputs:
        age:
            default: 1
            type: number
        favorites:
            default:
                color: red
            type: struct
        hungry:
            default: false
            type: boolean
        name:
            default: steppy
            type: string
    outputs:
        eye_color:
            type: string
            default: brown
---
exec:
    command:
        - echo
        - meet ${{inputs.name}}
        - who is ${{inputs.age}}
        - likes ${{inputs.favorites}}
        - and is hungry (${{inputs.hungry}}).
`,
		wantCompiled: `
spec:
    inputs:
        age:
            default: 1
            type: number
        favorites:
            default:
                color: red
            type: struct
        hungry:
            default: false
            type: boolean
        name:
            default: steppy
            type: string
    outputs:
        eye_color:
            type: string
            default: brown
    output_method: "outputs"
---
exec:
    command:
        - echo
        - meet ${{inputs.name}}
        - who is ${{inputs.age}}
        - likes ${{inputs.favorites}}
        - and is hungry (${{inputs.hungry}}).
type: exec
`,
	}, {
		name: "complex type: steps",
		steps: `
spec: {}
---
env:
    NAME: foo
outputs:
    eye_color: brown
run:
    - env:
          JOB_ID: ${{vars.id}}
          USER: srunner
      inputs:
          age: 1
          favorites:
              food:
                  - hamburger
                  - sausage
          hungry: false
          name: steppy
      name: foo_to_the_max
      func: https://gitlab.com/components/foo@v1
    - inputs:
          greeting: ${{steps.foo to the max.outputs.greeting}}
      name: foo_redux
      func: ../steps/redux
`,
		wantCompiled: `
spec:
    output_method: "outputs"
---
env:
    NAME: foo
type: steps
steps:
    - name: foo_to_the_max
      step:
          protocol: git
          url: "https://gitlab.com/components/foo"
          version: v1
          path: [ "steps" ]
          filename: func.yml
      env:
          JOB_ID: ${{vars.id}}
          USER: srunner
      inputs:
          age: 1
          favorites:
              food:
                  - hamburger
                  - sausage
          hungry: false
          name: steppy
    - name: foo_redux
      step:
          protocol: local
          path: [ '..', steps, redux ]
          filename: func.yml
      inputs:
          greeting: ${{steps.foo to the max.outputs.greeting}}
outputs:
    eye_color: brown
`,
	}, {
		name: "complex type: oci steps",
		steps: `
spec: {}
---
env:
    NAME: foo
outputs:
    eye_color: brown
run:
    - env:
          JOB_ID: ${{job.id}}
          USER: srunner
      inputs:
          age: 1
          favorites:
              food:
                  - hamburger
                  - sausage
          hungry: false
          name: steppy
      name: foo_to_the_max
      step: gitlab.com/components/foo:1
    - inputs:
          greeting: ${{steps.foo to the max.outputs.greeting}}
      name: foo_redux
      step: ../steps/redux
`,
		wantCompiled: `
spec:
    output_method: "outputs"
---
env:
    NAME: foo
type: steps
steps:
    - name: foo_to_the_max
      step:
          protocol: oci
          registry: "gitlab.com"
          repository: "components/foo"
          tag: "1"
          path: []
          filename: func.yml
      env:
          JOB_ID: ${{job.id}}
          USER: srunner
      inputs:
          age: 1
          favorites:
              food:
                  - hamburger
                  - sausage
          hungry: false
          name: steppy
    - name: foo_redux
      step:
          protocol: local
          path: [ '..', steps, redux ]
          filename: func.yml
      inputs:
          greeting: ${{steps.foo to the max.outputs.greeting}}
outputs:
    eye_color: brown
`,
	}, {
		name: "complex type: oci steps, digest instead of tag",
		steps: `
spec: {}
---
env:
    NAME: foo
outputs:
    eye_color: brown
run:
    - env:
          JOB_ID: ${{job.id}}
          USER: srunner
      inputs:
          age: 1
          favorites:
              food:
                  - hamburger
                  - sausage
          hungry: false
          name: steppy
      name: foo_to_the_max
      step: gitlab.com/components/foo@sha256:abcd1234567890abcdef1234567890abcdef1234567890abcdef1234567890ab
    - inputs:
          greeting: ${{steps.foo to the max.outputs.greeting}}
      name: foo_redux
      step: ../steps/redux
`,
		wantCompiled: `
spec:
    output_method: "outputs"
---
env:
    NAME: foo
type: steps
steps:
    - name: foo_to_the_max
      step:
          protocol: oci
          registry: "gitlab.com"
          repository: "components/foo"
          tag: "sha256:abcd1234567890abcdef1234567890abcdef1234567890abcdef1234567890ab"
          path: []
          filename: func.yml
      env:
          JOB_ID: ${{job.id}}
          USER: srunner
      inputs:
          age: 1
          favorites:
              food:
                  - hamburger
                  - sausage
          hungry: false
          name: steppy
    - name: foo_redux
      step:
          protocol: local
          path: [ '..', steps, redux ]
          filename: func.yml
      inputs:
          greeting: ${{steps.foo to the max.outputs.greeting}}
outputs:
    eye_color: brown
`,
	}, {
		name: "compile action keyword to step",
		steps: `
spec: {}
---
run:
    - name: find_something
      action: mikefarah/yq@master
      inputs:
          cmd: yq .name some.yaml
`,
		wantCompiled: `
spec:
    output_method: "outputs"
---
type: steps
steps:
    - name: find_something
      step:
          protocol: git
          url: "https://gitlab.com/components/action-runner"
          version: main
          filename: func.yml
      inputs:
          action: mikefarah/yq@master
          inputs:
              cmd: yq .name some.yaml
`,
	}, {
		name: "compile delegate output method",
		steps: `
spec:
  outputs: delegate
---
run:
    - name: delegate_me
      func: https://gitlab.com/components/foo@v1
delegate: delegate_me
`,
		wantCompiled: `
spec:
    output_method: delegate
---
type: steps
steps:
    - name: delegate_me
      step:
          protocol: git
          url: "https://gitlab.com/components/foo"
          version: v1
          path: [ "steps" ]
          filename: func.yml
delegate: delegate_me
`,
	}, {
		name: "compile oci delegate output method",
		steps: `
spec:
  outputs: delegate
---
run:
    - name: delegate_me
      step: gitlab.com/components/foo:1
delegate: delegate_me
`,
		wantCompiled: `
spec:
    output_method: delegate
---
type: steps
steps:
    - name: delegate_me
      step:
          protocol: oci
          registry: "gitlab.com"
          repository: "components/foo"
          tag: "1"
          path: []
          filename: func.yml
delegate: delegate_me
`,
	}, {
		name: "input array containing object",
		steps: `
{}
---
run:
  - name: object_in_array
    func: ./
    inputs:
      array:
        - object:
            key: value
`,
		wantCompiled: `
spec:
    inputs: {}
    output_method: "outputs"
---
type: steps
steps:
    - name: object_in_array
      step:
          protocol: local
          path: [ "." ]
          filename: "func.yml"
      inputs:
        array:
          - object:
              key: value
`,
	}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			spec, step, err := ReadSteps(c.steps)
			require.NoError(t, err)
			protoSpec, err := spec.Compile()
			require.NoError(t, err)
			protoDef, err := step.Compile()
			require.NoError(t, err)
			protoSpecDef := &proto.SpecDefinition{
				Spec:       protoSpec,
				Definition: protoDef,
			}
			if c.wantErr {
				require.Error(t, err)
				require.Nil(t, protoSpecDef)
			} else {
				require.NoError(t, err)

				wantSpecDef := readProto(t, c.wantCompiled)
				if !protobuf.Equal(wantSpecDef, protoSpecDef) {
					t.Errorf("wanted:\n%+v\ngot:\n%+v", wantSpecDef, protoSpecDef)
				}
			}
		})
	}
}

func readProto(t *testing.T, content string) *proto.SpecDefinition {
	var spec proto.Spec
	var definition proto.Definition

	err := unmarshalProto(content, &spec, &definition)
	require.NoError(t, err)

	return &proto.SpecDefinition{Spec: &spec, Definition: &definition}
}

func unmarshalProto(input string, subjects ...protoreflect.ProtoMessage) error {
	d := yaml.NewDecoder(strings.NewReader(input))
	d.KnownFields(true)

	for _, subject := range subjects {
		var decoded any
		err := d.Decode(&decoded)
		if err != nil {
			return fmt.Errorf("decoding: %w", err)
		}

		// convert to json
		encoded, err := json.Marshal(decoded)
		if err != nil {
			return fmt.Errorf("converting to json: %w", err)
		}

		// convert to proto
		if err := protojson.Unmarshal(encoded, subject); err != nil {
			return fmt.Errorf("converting to proto: %w", err)
		}
	}

	return nil
}

func TestCompileValidation(t *testing.T) {
	t.Run("spec: outputs string must be delegate", func(t *testing.T) {
		// Build the struct directly to bypass ReadSteps and its JSON schema check,
		// confirming Compile() has its own guard.
		spec := &Spec{Spec: &Signature{Outputs: "not-delegate"}}
		_, err := spec.Compile()
		require.ErrorContains(t, err, `outputs: invalid value "not-delegate", must be "delegate"`)
	})

	t.Run("step: git url required", func(t *testing.T) {
		// url: "" passes JSON schema (no minLength constraint) but is caught by
		// step.validate() in Compile(). This verifies the Compile-time guard is in place.
		spec, step, err := ReadSteps(`
{}
---
run:
  - name: my_step
    func:
      git:
        url: ""
        rev: v1
`)
		require.NoError(t, err)
		require.NoError(t, err)
		_, err = spec.Compile()
		require.NoError(t, err)
		_, err = step.Compile()
		require.ErrorContains(t, err, "step[0]: field url in git: required")
	})
}

func TestReferenceCompiler(t *testing.T) {
	cases := []struct {
		step    string
		want    *proto.Step_Reference
		wantErr bool
	}{{
		step:    "step: invalid",
		wantErr: true,
	}, {
		step: "func: .",
		want: &proto.Step_Reference{
			Protocol: proto.StepReferenceProtocol_local,
			Url:      "",
			Path:     []string{"."},
			Filename: "func.yml",
			Version:  "",
		},
	}, {
		step: "func: ./path/to/my/file",
		want: &proto.Step_Reference{
			Protocol: proto.StepReferenceProtocol_local,
			Url:      "",
			Path:     []string{".", "path", "to", "my", "file"},
			Filename: "func.yml",
			Version:  "",
		},
	}, {
		step: "func: gitlab.com/components/script@v1",
		want: &proto.Step_Reference{
			Protocol: proto.StepReferenceProtocol_git,
			Url:      "https://gitlab.com/components/script",
			Path:     []string{"steps"},
			Filename: "func.yml",
			Version:  "v1",
		},
	}, {
		step: "func: gitlab.com/components/script:1",
		want: &proto.Step_Reference{
			Protocol:   proto.StepReferenceProtocol_oci,
			Registry:   "gitlab.com",
			Repository: "components/script",
			Path:       []string{},
			Filename:   "func.yml",
			Tag:        "1",
		},
	}, {
		step: "func: gitlab.com/components/script@sha256:abcd1234567890abcdef1234567890abcdef1234567890abcdef1234567890ab",
		want: &proto.Step_Reference{
			Protocol:   proto.StepReferenceProtocol_oci,
			Registry:   "gitlab.com",
			Repository: "components/script",
			Path:       []string{},
			Filename:   "func.yml",
			Tag:        "sha256:abcd1234567890abcdef1234567890abcdef1234567890abcdef1234567890ab",
		},
	}, {
		step: "step: https://gitlab.com/components/script@v1",
		want: &proto.Step_Reference{
			Protocol: proto.StepReferenceProtocol_git,
			Url:      "https://gitlab.com/components/script",
			Path:     []string{"steps"},
			Filename: "func.yml",
			Version:  "v1",
		},
	}, {
		step: "func: gitlab.com/components/script:1",
		want: &proto.Step_Reference{
			Protocol:   proto.StepReferenceProtocol_oci,
			Registry:   "gitlab.com",
			Repository: "components/script",
			Path:       []string{},
			Filename:   "func.yml",
			Tag:        "1",
		},
	}, {
		step: "func: gitlab.com/components/script/-/sub-step@v1",
		want: &proto.Step_Reference{
			Protocol: proto.StepReferenceProtocol_git,
			Url:      "https://gitlab.com/components/script",
			Path:     []string{"steps", "sub-step"},
			Filename: "func.yml",
			Version:  "v1",
		},
	}, {
		step: "func: gitlab.com/components/script:1 sub-step",
		want: &proto.Step_Reference{
			Protocol:   proto.StepReferenceProtocol_oci,
			Registry:   "gitlab.com",
			Repository: "components/script",
			Path:       []string{"sub-step"},
			Filename:   "func.yml",
			Tag:        "1",
		},
	}, {
		step: "func: gitlab.com/components/script/-/my-step.yml@v1",
		want: &proto.Step_Reference{
			Protocol: proto.StepReferenceProtocol_git,
			Url:      "https://gitlab.com/components/script",
			Path:     []string{"steps"},
			Filename: "my-step.yml",
			Version:  "v1",
		},
	}, {
		step: "func: gitlab.com/components/script:1 my-step.yml",
		want: &proto.Step_Reference{
			Protocol:   proto.StepReferenceProtocol_oci,
			Registry:   "gitlab.com",
			Repository: "components/script",
			Path:       []string{},
			Filename:   "my-step.yml",
			Tag:        "1",
		},
	}, {
		step: "func: gitlab.com/components/script/-/sub-step/my-step.yml@v1",
		want: &proto.Step_Reference{
			Protocol: proto.StepReferenceProtocol_git,
			Url:      "https://gitlab.com/components/script",
			Path:     []string{"steps", "sub-step"},
			Filename: "my-step.yml",
			Version:  "v1",
		},
	}, {
		step: "step: gitlab.com/components/script:1 sub-step/my-step.yml",
		want: &proto.Step_Reference{
			Protocol:   proto.StepReferenceProtocol_oci,
			Registry:   "gitlab.com",
			Repository: "components/script",
			Path:       []string{"sub-step"},
			Filename:   "my-step.yml",
			Tag:        "1",
		},
	}, {
		step: `
func:
    git:
        url: gitlab.com/components/script
        dir: bash
        rev: v1
`,
		want: &proto.Step_Reference{
			Protocol: proto.StepReferenceProtocol_git,
			Url:      "https://gitlab.com/components/script",
			Path:     []string{"bash"},
			Filename: "func.yml",
			Version:  "v1",
		},
	}, {
		step: `
func:
    git:
        url: gitlab.com/components/script
        dir: bash
        rev: v1
        file: my-func.yml
`,
		want: &proto.Step_Reference{
			Protocol: proto.StepReferenceProtocol_git,
			Url:      "https://gitlab.com/components/script",
			Path:     []string{"bash"},
			Filename: "my-func.yml",
			Version:  "v1",
		},
	}, {
		step: `
func:
    git:
        url: http://bad.idea.com/my-step
        rev: v1
`,
		want: &proto.Step_Reference{
			Protocol: proto.StepReferenceProtocol_git,
			Url:      "http://bad.idea.com/my-step",
			Path:     nil,
			Filename: "func.yml",
			Version:  "v1",
		},
	}, {
		step: `
func:
    git:
        url: gitlab.com/components/script
        rev: v2.1
`,
		want: &proto.Step_Reference{
			Protocol: proto.StepReferenceProtocol_git,
			Url:      "https://gitlab.com/components/script",
			Path:     nil,
			Filename: "func.yml",
			Version:  "v2.1",
		},
	}, {
		step: `
func:
    git:
        url: gitlab.com/components/script
        rev: 20e9c40c
`,
		want: &proto.Step_Reference{
			Protocol: proto.StepReferenceProtocol_git,
			Url:      "https://gitlab.com/components/script",
			Path:     nil,
			Filename: "func.yml",
			Version:  "20e9c40c",
		},
	}, {
		step: `
func:
    git:
        url: gitlab.com/components/script
        rev: 20e9c40c9213f2a044e4a81906956a779af3da4b
`,
		want: &proto.Step_Reference{
			Protocol: proto.StepReferenceProtocol_git,
			Url:      "https://gitlab.com/components/script",
			Path:     nil,
			Filename: "func.yml",
			Version:  "20e9c40c9213f2a044e4a81906956a779af3da4b",
		},
	}, {
		step: `
func: http://gitlab-ci-token:ABCDEF@gitlab.com/josephburnett/hello-private-repo.git@main
`,
		want: &proto.Step_Reference{
			Protocol: proto.StepReferenceProtocol_git,
			Url:      "http://gitlab-ci-token:ABCDEF@gitlab.com/josephburnett/hello-private-repo.git",
			Path:     []string{"steps"},
			Filename: "func.yml",
			Version:  "main",
		},
	}, {
		step: `
func:
`,
		wantErr: true,
	}}

	for _, c := range cases {
		t.Run(c.step, func(t *testing.T) {
			step := &Step{}
			err := unmarshalSchema(c.step, step)
			require.NoError(t, err)
			got, err := step.CompileStep()
			if c.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				require.NotNil(t, got)
				require.True(t, protobuf.Equal(c.want, got.Step), "want %v. got %v", c.want, got.Step)
			}
		})
	}
}
