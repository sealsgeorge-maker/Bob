package expression

import (
	"encoding/json"
	"fmt"

	"gitlab.com/gitlab-org/moa"
	"gitlab.com/gitlab-org/moa/value"
	"google.golang.org/protobuf/types/known/structpb"
)

func Expand(obj *InterpolationContext, value *structpb.Value) (*structpb.Value, error) {
	return expand(toMoaEnv(obj), value)
}

// The ExpandString rewrites string and returns string
func ExpandString(obj *InterpolationContext, value string) (string, error) {
	return expandString(toMoaEnv(obj), value)
}

func expand(env value.Value, value *structpb.Value) (*structpb.Value, error) {
	switch value.Kind.(type) {
	case *structpb.Value_StringValue:
		return interpolateString(env, value.GetStringValue())

	case *structpb.Value_StructValue:
		return expandStruct(env, value.GetStructValue())

	case *structpb.Value_ListValue:
		return expandList(env, value.GetListValue())

	default:
		return value, nil
	}
}

func expandString(env value.Value, value string) (string, error) {
	res, err := interpolateString(env, value)
	if err != nil {
		return "", err
	}

	switch res.Kind.(type) {
	case *structpb.Value_StringValue:
		return res.GetStringValue(), nil
	default:
		b, err := json.Marshal(res)
		return string(b), err
	}
}

func expandStruct(env value.Value, value *structpb.Struct) (*structpb.Value, error) {
	res := &structpb.Struct{Fields: make(map[string]*structpb.Value, len(value.Fields))}

	for key, val := range value.Fields {
		newKey, err := expandString(env, key)
		if err != nil {
			return nil, err
		}

		newValue, err := expand(env, val)
		if err != nil {
			return nil, err
		}

		res.Fields[newKey] = newValue
	}

	return structpb.NewStructValue(res), nil
}

func expandList(env value.Value, value *structpb.ListValue) (*structpb.Value, error) {
	res := &structpb.ListValue{Values: make([]*structpb.Value, len(value.Values))}

	for i, val := range value.Values {
		newValue, err := expand(env, val)
		if err != nil {
			return nil, err
		}

		res.Values[i] = newValue
	}
	return structpb.NewListValue(res), nil
}

func interpolateString(env value.Value, value string) (*structpb.Value, error) {
	if value == "" {
		return structpb.NewStringValue(""), nil
	}

	expr, err := moa.ParseTemplate(value)
	if err != nil {
		return nil, FormatParseErr(err, value)
	}

	result, err := moa.Evaluate(expr, env)
	if err != nil {
		return nil, FormatEvalErr(err, value)
	}

	structPbResult, err := MoaValueToStructPbValue(result)
	if err != nil {
		return nil, fmt.Errorf("expression: %w", err)
	}

	return structPbResult, nil
}

func toMoaEnv(val *InterpolationContext) value.Value {
	env := NewEnv()

	for ctx, val := range val.ToStructPbValue().GetStructValue().Fields {
		env.AddContext(ctx, StructPbValueToMoaValue(val))
	}

	return env.Value()
}
