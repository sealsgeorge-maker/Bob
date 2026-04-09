package expression_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/internal/expression"
	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
)

func textContextSteps(t *testing.T) *expression.InterpolationContext {
	jobVarsBldr := bldr.JobVars(t).WithValue("job_id", "1982")

	return &expression.InterpolationContext{
		Env: map[string]string{
			"MOVIE": "tron",
			"WHERE": "inside",
		},
		ExportFile: "export_file",
		Inputs: map[string]*structpb.Value{
			"name": structpb.NewStringValue("Kevin Flynn"),
			"light_cycle": structpb.NewStructValue(&structpb.Struct{Fields: map[string]*structpb.Value{
				"color":  structpb.NewStringValue("yellow"),
				"number": structpb.NewNumberValue(3),
			}}),
			"team_members": structpb.NewListValue(&structpb.ListValue{Values: []*structpb.Value{
				structpb.NewStringValue("tron"),
				structpb.NewStringValue("ram"),
				structpb.NewStringValue("flynn"),
			}}),
		},
		Vars:        jobVarsBldr.Build(),
		OutputFile:  "output_file",
		FuncDir:     "step.dir",
		StepResults: map[string]*expression.StepResultView{},
		WorkDir:     "work.dir",
	}
}

func TestExpandString(t *testing.T) {
	expandStringTests := []struct {
		name        string
		value       string
		expectedStr string
		expectedErr string
	}{
		{
			name:        "job variable without spaces",
			value:       "${{vars.job_id}}",
			expectedStr: "1982",
		},
		{
			name:        "job variable with spaces",
			value:       "${{ vars.job_id }}",
			expectedStr: "1982",
		},
		{
			name:        "multiple variables in template",
			value:       "${{ vars.job_id }}:${{ env.MOVIE }}",
			expectedStr: "1982:tron",
		},
		{
			name:        "undefined job key error",
			value:       "${{ vars.undefined_key }}",
			expectedErr: `[8:22] evaluating expression failed at ".undefined_key": attribute not found`,
		},
		{
			name:        "nested expression error",
			value:       `${{ job["${{ vars.key }}"] }}`,
			expectedErr: `[17:21] evaluating expression failed at ".key": attribute not found`,
		},
		{
			name:        "input struct as JSON string",
			value:       `${{inputs.light_cycle}}`,
			expectedStr: `{"color":"yellow","number":3}`,
		},
		{
			name:        "template with string conversion function",
			value:       `PREFIX ${{ str(inputs.light_cycle['number']) }} SUFFIX`,
			expectedStr: `PREFIX 3 SUFFIX`,
		},
	}

	for _, est := range expandStringTests {
		t.Run(est.name, func(t *testing.T) {
			got, err := expression.ExpandString(textContextSteps(t), est.value)
			if est.expectedErr != "" {
				require.Error(t, err)
				require.ErrorContains(t, err, est.expectedErr)
			} else {
				require.NoError(t, err)
				require.Equal(t, est.expectedStr, got)
			}
		})
	}
}

func TestExpand(t *testing.T) {
	cases := []struct {
		name    string
		value   *structpb.Value
		want    *structpb.Value
		wantErr error
	}{
		{
			name:  "empty string",
			value: structpb.NewStringValue(""),
			want:  structpb.NewStringValue(""),
		},
		{
			name:  "job variable interpolation",
			value: structpb.NewStringValue("${{vars.job_id}}"),
			want:  structpb.NewStringValue("1982"),
		},
		{
			name:  "environment variable MOVIE",
			value: structpb.NewStringValue("${{env.MOVIE}}"),
			want:  structpb.NewStringValue("tron"),
		},
		{
			name:  "environment variable WHERE",
			value: structpb.NewStringValue("${{env.WHERE}}"),
			want:  structpb.NewStringValue("inside"),
		},
		{
			name:  "input variable name",
			value: structpb.NewStringValue("${{inputs.name}}"),
			want:  structpb.NewStringValue("Kevin Flynn"),
		},
		{
			name:  "input struct variable",
			value: structpb.NewStringValue("${{inputs.light_cycle}}"),
			want: structpb.NewStructValue(&structpb.Struct{Fields: map[string]*structpb.Value{
				"color":  structpb.NewStringValue("yellow"),
				"number": structpb.NewNumberValue(3),
			}}),
		},
		{
			name:  "template with expression and string conversion",
			value: structpb.NewStringValue("PREFIX ${{ str(inputs.light_cycle['number']) }} SUFFIX"),
			want:  structpb.NewStringValue(`PREFIX 3 SUFFIX`),
		},
		{
			name:  "input list variable",
			value: structpb.NewStringValue("${{inputs.team_members}}"),
			want: structpb.NewListValue(&structpb.ListValue{Values: []*structpb.Value{
				structpb.NewStringValue("tron"),
				structpb.NewStringValue("ram"),
				structpb.NewStringValue("flynn"),
			}}),
		},
		{
			name: "struct with interpolated value",
			value: structpb.NewStructValue(&structpb.Struct{Fields: map[string]*structpb.Value{
				"replace within": structpb.NewStringValue("${{inputs.name}}"),
			}}),
			want: structpb.NewStructValue(&structpb.Struct{Fields: map[string]*structpb.Value{
				"replace within": structpb.NewStringValue("Kevin Flynn"),
			}}),
		},
		{
			name: "struct with interpolated keys and values",
			value: structpb.NewStructValue(&structpb.Struct{Fields: map[string]*structpb.Value{
				"${{inputs.name}}": structpb.NewStructValue(&structpb.Struct{Fields: map[string]*structpb.Value{
					"${{env.MOVIE}}": structpb.NewStringValue("${{env.WHERE}}"),
				}}),
			}}),
			want: structpb.NewStructValue(&structpb.Struct{Fields: map[string]*structpb.Value{
				"Kevin Flynn": structpb.NewStructValue(&structpb.Struct{Fields: map[string]*structpb.Value{
					"tron": structpb.NewStringValue("inside"),
				}}),
			}}),
		},
		{
			name: "list with interpolated value",
			value: structpb.NewListValue(&structpb.ListValue{Values: []*structpb.Value{
				structpb.NewStringValue("${{inputs.name}}"),
			}}),
			want: structpb.NewListValue(&structpb.ListValue{Values: []*structpb.Value{
				structpb.NewStringValue("Kevin Flynn"),
			}}),
		},
		{
			name:  "complex template string",
			value: structpb.NewStringValue("Hello, my name is ${{inputs.name}}. You killed my process. Prepare to SIGTERM."),
			want:  structpb.NewStringValue("Hello, my name is Kevin Flynn. You killed my process. Prepare to SIGTERM."),
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			steps := textContextSteps(t)
			got, err := expression.Expand(steps, c.value)
			if c.wantErr != nil {
				require.Equal(t, c.wantErr, err)
			} else {
				require.Nil(t, err)
				require.Equal(t, c.want, got)
			}
		})
	}
}
