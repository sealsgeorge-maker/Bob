package expression

import (
	"fmt"

	"gitlab.com/gitlab-org/moa/value"
	"google.golang.org/protobuf/types/known/structpb"
)

func StructPbValueToMoaValue(val *structpb.Value) value.Value {
	if val == nil {
		return value.Null()
	}

	switch val.GetKind().(type) {
	case *structpb.Value_NullValue:
		return value.Null()
	case *structpb.Value_NumberValue:
		return value.Number(val.GetNumberValue())
	case *structpb.Value_StringValue:
		return value.String(val.GetStringValue())
	case *structpb.Value_BoolValue:
		return value.Bool(val.GetBoolValue())
	case *structpb.Value_StructValue:
		return structPbMapToMoaMap(val.GetStructValue().GetFields())
	case *structpb.Value_ListValue:
		return structPbListToMoaList(val.GetListValue().GetValues())
	default:
		return value.Null()
	}
}

func structPbMapToMoaMap(vals map[string]*structpb.Value) value.Value {
	keyVals := make([]value.Value, len(vals)*2)

	i := 0
	for key, val := range vals {
		keyVals[i] = value.String(key)
		keyVals[i+1] = StructPbValueToMoaValue(val)
		i += 2
	}

	return value.MustMap(keyVals...)
}

func structPbListToMoaList(listVals []*structpb.Value) value.Value {
	values := make([]value.Value, len(listVals))

	for i, v := range listVals {
		values[i] = StructPbValueToMoaValue(v)
	}

	return value.NewList(values...)
}

func MoaValueToStructPbValue(val value.Value) (*structpb.Value, error) {
	switch val.Kind() {
	case value.NullKind:
		return structpb.NewNullValue(), nil
	case value.NumberKind:
		floatVal, err := val.Float()
		if err != nil {
			return nil, fmt.Errorf("converting to number: %w", err)
		}
		return structpb.NewNumberValue(floatVal), nil
	case value.StringKind:
		return structpb.NewStringValue(val.String()), nil
	case value.BoolKind:
		return structpb.NewBoolValue(val.Truthy()), nil
	case value.ArrayKind:
		return moaListToStructPbValue(val)
	case value.ObjectKind:
		return moaObjectToStructPbValue(val)
	case value.FuncKind:
		return nil, fmt.Errorf("converting to function: not supported")
	}
	return nil, fmt.Errorf("converting value: unsupported type %s", val.Kind().String())
}

func moaObjectToStructPbValue(val value.Value) (*structpb.Value, error) {
	mapper, err := val.Mapper()
	if err != nil {
		return nil, fmt.Errorf("converting to object: %w", err)
	}

	fields := make(map[string]*structpb.Value, mapper.Len())

	for k, v := range mapper.All() {
		structPbVal, err := MoaValueToStructPbValue(v)
		if err != nil {
			return nil, fmt.Errorf("converting object field %q: %w", k.String(), err)
		}

		fields[k.String()] = structPbVal
	}

	return structpb.NewStructValue(&structpb.Struct{Fields: fields}), nil
}

func moaListToStructPbValue(val value.Value) (*structpb.Value, error) {
	iter, err := val.Indexer()
	if err != nil {
		return nil, fmt.Errorf("converting to array: %w", err)
	}

	values := make([]*structpb.Value, iter.Len())

	for i, item := range iter.All() {
		structPbVal, err := MoaValueToStructPbValue(item)
		if err != nil {
			return nil, fmt.Errorf("converting array item at index %d: %w", i, err)
		}

		values[i] = structPbVal
	}

	return structpb.NewListValue(&structpb.ListValue{Values: values}), nil
}
