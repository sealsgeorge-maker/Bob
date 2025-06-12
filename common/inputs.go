package common

import (
	"fmt"

	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/api/expression"
)

/*
JobInput understands inputs provide to the job.

Inputs can be strings, numbers, booleans, an array of un-typed values, or a struct with un-typed keys and values.

Inputs can be sensitive, indicating that they will be masked in job output. Sensitive input values cannot be passed to
non-sensitive inputs.
*/
type JobInput struct {
	Key   string     `json:"key"`
	Value InputValue `json:"value"`
}

type InputValue struct {
	Type      string `json:"type"`
	Value     any    `json:"content"`
	Sensitive bool   `json:"sensitive"`
}

// this is silly, it should be marshalled into the appropriate type straight away
func (iv InputValue) toStructPbValue() (*structpb.Value, error) {
	switch iv.Type {
	case "string":
		val, ok := iv.Value.(string)
		if !ok {
			return nil, fmt.Errorf("failed to convert input value of type string to string")
		}

		return structpb.NewStringValue(val), nil
	case "number":
		val, ok := iv.Value.(float64)
		if !ok {
			return nil, fmt.Errorf("failed to convert input value of type number to float64")
		}

		return structpb.NewNumberValue(val), nil
	case "null":
		return structpb.NewNullValue(), nil
	case "boolean":
		val, ok := iv.Value.(bool)
		if !ok {
			return nil, fmt.Errorf("failed to convert input value of type boolean to bool")
		}

		return structpb.NewBoolValue(val), nil
	case "array":
		val, ok := iv.Value.([]any)
		if !ok {
			return nil, fmt.Errorf("failed to convert input value of type array to array")
		}

		list, err := structpb.NewList(val)
		if err != nil {
			return nil, fmt.Errorf("failed to parse input value of type array: %w", err)
		}

		return structpb.NewListValue(list), nil
	case "struct":
		val, ok := iv.Value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("failed to convert input value of type struct to key values")
		}

		keyValues, err := structpb.NewStruct(val)
		if err != nil {
			return nil, fmt.Errorf("failed to parse input value of type struct: %w", err)
		}

		return structpb.NewStructValue(keyValues), nil
	default:
		return nil, fmt.Errorf("unsupported input value type %q", iv.Type)
	}
}

type JobInputs []JobInput

func (ji JobInputs) ExpandValue(value string) (string, error) {
	if ji == nil {
		return value, nil
	}

	inputs := make([]*expression.StepsJobInput, len(ji))

	for i, jobInput := range ji {
		value, err := jobInput.Value.toStructPbValue()
		if err != nil {
			return "", fmt.Errorf("expand job inputs: input %q: %w", jobInput.Key, err)
		}

		inputs[i] = &expression.StepsJobInput{
			Key:       jobInput.Key,
			Sensitive: jobInput.Value.Sensitive,
			Value:     value,
		}
	}

	expanded, err := expression.Expand(inputs, structpb.NewStringValue(value))
	if err != nil {
		return "", fmt.Errorf("expand job inputs: %w", err)
	}

	expandedType := getValueTypeString(expanded)

	if expandedType != "string" {
		return "", fmt.Errorf("expand job inputs: expression %q: must expand to type string, instead expands to type %s", value, expandedType)
	}

	return expanded.GetStringValue(), nil
}

func getValueTypeString(value *structpb.Value) string {
	if value == nil {
		return "nil"
	}

	switch value.GetKind().(type) {
	case *structpb.Value_StringValue:
		return "string"
	case *structpb.Value_NumberValue:
		return "number"
	case *structpb.Value_BoolValue:
		return "bool"
	case *structpb.Value_NullValue:
		return "null"
	case *structpb.Value_StructValue:
		return "struct"
	case *structpb.Value_ListValue:
		return "list"
	default:
		return "unknown"
	}
}
