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
	Key       string          `json:"key"`
	Value     *structpb.Value `json:"value"`     // we can change this later without a breaking change if required, such as supporting additional input types
	Sensitive bool            `json:"sensitive"` // secrets should be sensitive: true
}

type JobInputs []JobInput

func (ji JobInputs) ExpandValue(value string) (string, error) {
	if ji == nil {
		return value, nil
	}

	inputs := make([]*expression.StepsJobInput, len(ji))

	for i, jobInput := range ji {
		inputs[i] = &expression.StepsJobInput{
			Key:       jobInput.Key,
			Sensitive: jobInput.Sensitive,
			Value:     jobInput.Value,
		}
	}

	expanded, err := expression.Expand(inputs, structpb.NewStringValue(value))
	if err != nil {
		return "", fmt.Errorf("expand job input: %w", err)
	}

	expandedType := getValueTypeString(expanded)

	if expandedType != "string" {
		return "", fmt.Errorf("expand job input: expression %q: must expand to type string, instead expands to type %s", value, expandedType)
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
