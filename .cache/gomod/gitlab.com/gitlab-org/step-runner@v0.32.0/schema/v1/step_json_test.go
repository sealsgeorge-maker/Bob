package schema

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func TestStepSchemaValidate(t *testing.T) {
	cases := []struct {
		name    string
		step    string
		wantErr bool
	}{{
		name: "local step",
		step: `
name: my_step
func: ./my-step
`,
	}, {
		name: "remote step",
		step: `
name: my_step
func: gitlab.com/my-org/my-step@v1
`,
	}, {
		name: "remote nested step",
		step: `
name: my_step
func:
  git:
    url: gitlab.com/my-org/my-step
    rev: v1
`,
	}, {
		name:    "remote nested step missing rev",
		wantErr: true,
		step: `
name: my_step
func:
  git:
    url: gitlab.com/my-org/my-step
`,
	}, {
		name:    "remote nested step missing url",
		wantErr: true,
		step: `
name: my_step
func:
  git:
    rev: v1
`,
	}, {
		name: "remote nested step with dir",
		step: `
name: my_step
func:
  git:
    url: gitlab.com/my-org/my-step
    rev: v1
    dir: sub-dir
    file: my-func.yml
`,
	}, {
		name:    "remote nested step with additional properties",
		wantErr: true,
		step: `
name: my_step
func:
  git:
    additional: property
`,
	}, {
		name: "script step",
		step: `
name: my_step
script: my-script
`,
	}, {
		name:    "empty script step",
		wantErr: true,
		step: `
name: my_step
script: ""
`,
	}, {
		name: "remote action",
		step: `
name: my_step
action: my-action@v1
`,
	}, {
		name: "exec",
		step: `
exec:
  command: [ my-binary ]
`,
	}, {
		name:    "exec without command",
		wantErr: true,
		step: `
exec: {}
`,
	}, {
		name:    "exec with empty command",
		wantErr: true,
		step: `
exec:
  command: []
`,
	}, {
		name: "exec with work dir",
		step: `
exec: 
  command: [ my-binary ]
  work_dir: sub-dir
`,
	}, {
		name:    "empty step invalid",
		wantErr: true,
		step:    "",
	}, {
		name:    "step mutually exclusive with script",
		wantErr: true,
		step: `
script: echo hello world
action: my-action@v1
`,
	}, {
		name:    "step mutually exclusive with action",
		wantErr: true,
		step: `
func: ./my-step
action: my-action@v1
`,
	}, {
		name:    "step mutually exclusive with exec",
		wantErr: true,
		step: `
func: ./my-step
exec:
  command: [ bash, -c, "echo hello world" ]
`,
	}, {
		name:    "step mutually exclusive with run",
		wantErr: true,
		step: `
func: ./my-step
run:
  - func: ./my-step
`,
	}, {
		name:    "script mutually exclusive with action",
		wantErr: true,
		step: `
script: echo hello world
action: my-action@v1
`,
	}, {
		name:    "script mutually exclusive with exec",
		wantErr: true,
		step: `
script: echo hello world
exec:
  command: [ my-binary ]
`,
	}, {
		name:    "script mutually exclusive with run",
		wantErr: true,
		step: `
script: echo hello world
run:
  - func: ./my-step
`,
	}, {
		name:    "action mutually exclusive with exec",
		wantErr: true,
		step: `
action: my-action@v1
exec:
  command: [ my-binary ]
`,
	}, {
		name:    "action mutually exclusive with run",
		wantErr: true,
		step: `
action: my-action@v1
run:
  - func: ./my-step
`,
	}, {
		name:    "exec mutually exclusive with run",
		wantErr: true,
		step: `
exec:
  command: [ my-binary ]
run:
  - func: ./my-step
`,
	}, {
		name:    "mutual exclusion recursively",
		wantErr: true,
		step: `

run:
  - func: gitlab.com/components/my-step
    exec:
      command: [echo, "hello world"]
    run:
      - func: gitlab.com/components/another-step
`,
	}, {
		name: "name must be alphanumeric",
		step: `
run:
    - name: not allowed to have a space
      script: echo hello world
`,
		wantErr: true,
	}, {
		name: "env names must be alphanumeric",
		step: `
run:
    - name: my_step
      func: ./my-step
      env:
          invalid name: foo
`,
		wantErr: true,
	}, {
		name: "output names must be alphanumeric",
		step: `
run:
    - name: my_step
      func: ./my-step
outputs:
    invalid name: foo
`,
		wantErr: true,
	}, {
		name: "oci step",
		step: `
name: my_step
func:
  oci:
    registry: registry.gitlab.com
    repository: gitlab-org/step-runner
    tag: 0.3.0
    dir: /path/to/step
    file: func.yml
`,
	}, {
		name: "oci step with missing url",
		step: `
name: my_step
func:
  oci:
    tag: 0.3.0
`,
		wantErr: true,
	}, {
		name: "oci step with missing tag",
		step: `
name: my_step
func:
  oci:
    url: registry.gitlab.com/gitlab-org/step-runner
`,
		wantErr: true,
	}, {
		name: "step with missing oci or git reference",
		step: `
name: my_step
func: {}
`,
		wantErr: true,
	}, {
		name:    "step with missing step ref",
		step:    `name: my_step`,
		wantErr: true,
	}, {
		name: "step with both step and func ref",
		step: `
name: my_step
step: ./my-step
func: ./my-step`,
		wantErr: true,
	},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var untyped any
			err := yaml.Unmarshal([]byte(c.step), &untyped)
			require.NoError(t, err)
			if c.wantErr {
				require.Error(t, stepSchema.Validate(untyped))
			} else {
				require.NoError(t, stepSchema.Validate(untyped))
			}
		})
	}
}
