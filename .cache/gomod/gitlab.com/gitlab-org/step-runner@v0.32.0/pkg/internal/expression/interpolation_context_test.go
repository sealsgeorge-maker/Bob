package expression_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/internal/expression"
	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
)

func TestConvertToStructPbValue(t *testing.T) {
	tests := []struct {
		field    string
		ic       *expression.InterpolationContext
		expected *structpb.Value
	}{
		{
			field: "env",
			ic:    bldr.InterpolationCtx().WithEnv(map[string]string{"HOME": "/user/fred"}).Build(),
			expected: structpb.NewStructValue(&structpb.Struct{
				Fields: map[string]*structpb.Value{"HOME": structpb.NewStringValue("/user/fred")},
			}),
		},
		{
			field:    "export_file",
			ic:       bldr.InterpolationCtx().WithExportFile("/my-file").Build(),
			expected: structpb.NewStringValue("/my-file"),
		},
		{
			field: "inputs",
			ic: bldr.InterpolationCtx().WithInputs(map[string]*structpb.Value{
				"version": structpb.NewStringValue("1.0.0"),
			}).Build(),
			expected: structpb.NewStructValue(&structpb.Struct{
				Fields: map[string]*structpb.Value{"version": structpb.NewStringValue("1.0.0")},
			}),
		},
		{
			field: "job",
			ic: bldr.InterpolationCtx().WithJobVars(map[string]*structpb.Value{
				"GITLAB_USERNAME": structpb.NewStringValue("bobby"),
			}).Build(),
			expected: structpb.NewStructValue(&structpb.Struct{
				Fields: map[string]*structpb.Value{"GITLAB_USERNAME": structpb.NewStringValue("bobby")},
			}),
		},
		{
			field: "vars",
			ic: bldr.InterpolationCtx().WithJobVars(map[string]*structpb.Value{
				"GITLAB_USERNAME": structpb.NewStringValue("bobby"),
			}).Build(),
			expected: structpb.NewStructValue(&structpb.Struct{
				Fields: map[string]*structpb.Value{"GITLAB_USERNAME": structpb.NewStringValue("bobby")},
			}),
		},
		{
			field:    "output_file",
			ic:       bldr.InterpolationCtx().WithOutputFile("/my-file").Build(),
			expected: structpb.NewStringValue("/my-file"),
		},
		{
			field:    "step_dir",
			ic:       bldr.InterpolationCtx().WithFuncDir("/my-func/dir").Build(),
			expected: structpb.NewStringValue("/my-func/dir"),
		},
		{
			field:    "func_dir",
			ic:       bldr.InterpolationCtx().WithFuncDir("/my-func/dir").Build(),
			expected: structpb.NewStringValue("/my-func/dir"),
		},
		{
			field:    "work_dir",
			ic:       bldr.InterpolationCtx().WithWorkDir("/user/home").Build(),
			expected: structpb.NewStringValue("/user/home"),
		},
		{
			field: "steps",
			ic: bldr.InterpolationCtx().WithStepResults(map[string]*expression.StepResultView{
				"my_step": {Outputs: map[string]*structpb.Value{
					"message": structpb.NewStringValue("step_output_msg"),
				}},
			}).Build(),
			expected: structpb.NewStructValue(&structpb.Struct{
				Fields: map[string]*structpb.Value{"my_step": structpb.NewStructValue(&structpb.Struct{
					Fields: map[string]*structpb.Value{
						"outputs": structpb.NewStructValue(&structpb.Struct{
							Fields: map[string]*structpb.Value{
								"message": structpb.NewStringValue("step_output_msg"),
							},
						}),
					},
				})},
			}),
		},
	}

	for _, test := range tests {
		t.Run(test.field, func(t *testing.T) {
			value := test.ic.ToStructPbValue()
			actual := value.GetStructValue().Fields[test.field]
			require.Equal(t, test.expected, actual)
		})
	}
}
