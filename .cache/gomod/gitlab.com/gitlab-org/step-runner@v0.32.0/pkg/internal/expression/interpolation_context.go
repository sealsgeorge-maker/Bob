package expression

import (
	"google.golang.org/protobuf/types/known/structpb"
)

// InterpolationContext contains fields that can be accessed by expressions.
type InterpolationContext struct {
	Env         map[string]string
	ExportFile  string
	Inputs      map[string]*structpb.Value
	Vars        map[string]*structpb.Value
	OutputFile  string
	FuncDir     string
	StepResults map[string]*StepResultView
	WorkDir     string
}

func (ic *InterpolationContext) LookupEnv(key string) (string, bool) {
	val, exists := ic.Env[key]
	return val, exists
}

func (ic *InterpolationContext) ToStructPbValue() *structpb.Value {
	// convert env
	envMap := make(map[string]*structpb.Value)
	for k, v := range ic.Env {
		envMap[k] = structpb.NewStringValue(v)
	}

	// convert step-results
	stepResults := make(map[string]*structpb.Value)
	for k, v := range ic.StepResults {
		outputs := make(map[string]*structpb.Value)
		for k, v := range v.Outputs {
			outputs[k] = v
		}

		stepResults[k] = structpb.NewStructValue(&structpb.Struct{
			Fields: map[string]*structpb.Value{
				"outputs": structpb.NewStructValue(&structpb.Struct{Fields: outputs}),
			},
		})
	}

	fields := map[string]*structpb.Value{
		"env":         structpb.NewStructValue(&structpb.Struct{Fields: envMap}),
		"export_file": structpb.NewStringValue(ic.ExportFile),
		"inputs":      structpb.NewStructValue(&structpb.Struct{Fields: ic.Inputs}),
		"job":         structpb.NewStructValue(&structpb.Struct{Fields: ic.Vars}),
		"vars":        structpb.NewStructValue(&structpb.Struct{Fields: ic.Vars}),
		"output_file": structpb.NewStringValue(ic.OutputFile),
		"step_dir":    structpb.NewStringValue(ic.FuncDir),
		"func_dir":    structpb.NewStringValue(ic.FuncDir),
		"steps":       structpb.NewStructValue(&structpb.Struct{Fields: stepResults}),
		"work_dir":    structpb.NewStringValue(ic.WorkDir),
	}

	return structpb.NewStructValue(&structpb.Struct{Fields: fields})
}

type StepResultView struct {
	Outputs map[string]*structpb.Value `json:"outputs"`
}
