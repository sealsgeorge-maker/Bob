package bldr

import (
	"google.golang.org/protobuf/types/known/structpb"
)

type InputsBuilder struct {
	version   *structpb.Value
	common    *structpb.Value
	platforms *structpb.Value
}

func Inputs() *InputsBuilder {
	return &InputsBuilder{
		version: structpb.NewStringValue("1.2.3"),

		common: structpb.NewStructValue(&structpb.Struct{Fields: map[string]*structpb.Value{
			"files": structpb.NewStructValue(&structpb.Struct{Fields: map[string]*structpb.Value{
				"func.yml": structpb.NewStringValue("func.yml"),
			}}),
		}}),
		platforms: structFromFields(map[string]*structpb.Value{
			"linux/arm64": structFromFields(map[string]*structpb.Value{
				"files": structFromFields(mapToStructValue("func.yml", "func.yml")),
			}),
		}),
	}
}

func (bldr *InputsBuilder) WithVersion(version string) *InputsBuilder {
	bldr.version = structpb.NewStringValue(version)
	return bldr
}

func (bldr *InputsBuilder) WithPlatforms(platforms *structpb.Value) *InputsBuilder {
	bldr.platforms = platforms
	return bldr
}

func (bldr *InputsBuilder) WithCommon(common *structpb.Value) *InputsBuilder {
	bldr.common = common

	return bldr
}

func (bldr *InputsBuilder) Build() map[string]*structpb.Value {
	return map[string]*structpb.Value{
		"version":   bldr.version,
		"common":    bldr.common,
		"platforms": bldr.platforms,
	}
}

func structFromFields(fields map[string]*structpb.Value) *structpb.Value {
	return structpb.NewStructValue(&structpb.Struct{Fields: fields})
}

func mapToStructValue(vals ...string) map[string]*structpb.Value {
	if len(vals)%2 != 0 {
		panic("must pass in key/values to map to struct value")
	}

	fields := make(map[string]*structpb.Value, len(vals)/2)

	for i := 0; i <= len(fields); i += 2 {
		fields[vals[0]] = structpb.NewStringValue(vals[1])
	}

	return fields
}
