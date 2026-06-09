package resource_test

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/di"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource"
	"gitlab.com/gitlab-org/step-runner/proto"
)

func TestParser_Parse(t *testing.T) {
	t.Run("parses resource type", func(t *testing.T) {
		tests := []struct {
			name         string
			stepRef      *proto.Step_Reference
			expectedType any
		}{
			{
				name: "git",
				stepRef: &proto.Step_Reference{
					Protocol: proto.StepReferenceProtocol_git,
					Url:      "gitlab.com/user/repo",
					Path:     []string{},
					Filename: "func.yml",
					Version:  "main",
				},
				expectedType: (*resource.Git)(nil),
			},
			{
				name: "local",
				stepRef: &proto.Step_Reference{
					Protocol: proto.StepReferenceProtocol_local,
					Path:     []string{"path", "to", "step_dir"},
					Filename: "func.yml",
				},
				expectedType: (*resource.File)(nil),
			},
			{
				name: "dynamic",
				stepRef: &proto.Step_Reference{
					Protocol: proto.StepReferenceProtocol_dynamic,
					Url:      "${{vars.VARIABLE}}",
				},
				expectedType: (*resource.Dynamic)(nil),
			},
			{
				name: "function",
				stepRef: &proto.Step_Reference{
					Protocol: proto.StepReferenceProtocol_function,
					Path:     []string{"my-step-function"},
				},
				expectedType: (*resource.Function)(nil),
			},
			{
				name: "oci",
				stepRef: &proto.Step_Reference{
					Protocol:   proto.StepReferenceProtocol_oci,
					Registry:   "registry.gitlab.com",
					Repository: "group/project",
					Tag:        "1.0.0",
					Path:       []string{"my-step"},
					Filename:   "func.yml",
				},
				expectedType: (*resource.OCI)(nil),
			},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				parser, err := di.NewContainer().ResourceParser()
				require.NoError(t, err)

				stepResource, err := parser.Parse("/path/to/step", test.stepRef)
				require.NoError(t, err)

				expectedType := reflect.TypeOf(test.expectedType)
				actualType := reflect.TypeOf(stepResource)
				require.Equal(t, expectedType, actualType)
			})
		}
	})
}

func TestParser_ParseLocalStep(t *testing.T) {
	tests := []struct {
		name              string
		parentDir         string
		protoPath         []string
		protoStepPath     any
		expectDescription string
	}{
		{
			name:              "legacy proto field",
			parentDir:         "/parent/dir",
			protoPath:         []string{"path", "to", "step_dir"},
			expectDescription: "/parent/dir/path/to/step_dir/func.yml",
		},
		{
			name:              "proto paths field",
			parentDir:         "/parent/dir",
			protoStepPath:     &proto.Step_Reference_Paths{Paths: &proto.PathParts{Parts: []string{"path", "to", "step_dir"}}},
			expectDescription: "/parent/dir/path/to/step_dir/func.yml",
		},
		{
			name:              "proto expression field",
			protoStepPath:     &proto.Step_Reference_PathExp{PathExp: "${{env.STEP_DIR}}"},
			expectDescription: "${{env.STEP_DIR}}/func.yml",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			resParser, err := di.NewContainer().ResourceParser()
			require.NoError(t, err)

			stepRef := &proto.Step_Reference{
				Protocol: proto.StepReferenceProtocol_local,
				Path:     test.protoPath,
				Filename: "func.yml",
			}

			if val, ok := test.protoStepPath.(*proto.Step_Reference_Paths); ok {
				stepRef.StepPath = val
			}

			if val, ok := test.protoStepPath.(*proto.Step_Reference_PathExp); ok {
				stepRef.StepPath = val
			}

			stepResource, err := resParser.Parse(test.parentDir, stepRef)
			require.NoError(t, err)

			description := stepResource.(*resource.File).Describe()
			require.Equal(t, test.expectDescription, description)
		})
	}
}
