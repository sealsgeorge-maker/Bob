package eval

import (
	"testing"

	"gitlab.com/gitlab-org/moa/value"
)

func TestEval_ErrorPropagation(t *testing.T) {
	// Tests for error propagation through compound expressions.
	// Basic error cases (division by zero, type mismatches, missing properties, etc.)
	// are covered in their respective domain test files.
	tests := []testCase{
		// Errors propagate through nested expressions
		{"error in nested expression", "(5 + unknown) * 2", value.Null(), "attribute not found"},
		{"error in array element", "[1, 2, unknown]", value.Null(), "attribute not found"},
		{"error in object value", `{"key": unknown}`, value.Null(), "attribute not found"},
		{"error in function argument", "fn(unknown)", value.Null(), "attribute not found"},

		// First error wins (left-to-right evaluation)
		{"multiple errors left wins", "unknown1 + unknown2", value.Null(), "attribute not found"},
		{"error in left operand", "unknown + 5", value.Null(), "attribute not found"},

		// OR/AND do NOT suppress errors in the LHS
		{"or with missing property should error", "obj.missing || 'default'", value.Null(), "attribute not found"},
		{"or with out of bounds should error", "arr[999] || 'default'", value.Null(), "array index out of range"},

		// Errors in complex chains
		{"error in division in expression", "5 + 10 / 0 - 3", value.Null(), "division by zero"},
		{"error in modulo in expression", "5 + 10 % 0 - 3", value.Null(), "division by zero"},
		{"error in computed object key", "{(nullValue): 'value'}", value.Null(), "must evaluate to string"},
	}

	env := value.MustMap(
		value.String("obj"), value.MustMap(
			value.String("exists"), value.String("value"),
		),
		value.String("arr"), value.NewList(value.Number(1), value.Number(2), value.Number(3)),
		value.String("nullValue"), value.Null(),
		value.String("fn"), value.Func(func(v ...value.Value) (value.Value, error) {
			return value.String("result"), nil
		}),
	)

	for _, tc := range tests {
		t.Run(tc.Name, tc.test(env))
	}
}
