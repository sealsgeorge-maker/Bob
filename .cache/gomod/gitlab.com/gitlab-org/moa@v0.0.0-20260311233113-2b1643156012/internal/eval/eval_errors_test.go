package eval

import (
	"testing"

	"gitlab.com/gitlab-org/moa/value"
)

func TestEval_ErrorHandling(t *testing.T) {
	tests := []testCase{
		// Division by zero
		{"divide by zero", "10 / 0", value.Null(), "division by zero"},
		{"divide by zero in expression", "5 + 10 / 0", value.Null(), "division by zero"},
		{"divide by zero with variables", "value / zero", value.Null(), "division by zero"},

		// Modulo by zero
		{"modulo by zero", "10 % 0", value.Null(), "division by zero"},
		{"modulo by zero in expression", "5 + 10 % 0", value.Null(), "division by zero"},

		// Type errors in operations
		{"string plus number", "'hello' + 5", value.Null(), "string + number unsupported"},
		{"number plus string", "5 + 'hello'", value.Null(), "number + string unsupported"},
		{"boolean multiply number", "true * 5", value.Null(), "bool * number unsupported"},
		{"null divide number", "null / 5", value.Null(), "null / number unsupported"},
		{"array subtract array", "[1] - [2]", value.Null(), "array - array unsupported"},
		{"object plus object", "{} + {}", value.Null(), "object + object unsupported"},

		// Invalid unary operations
		{"unary plus on string", "+'hello'", value.Null(), "unary + only supported on numbers"},
		{"unary minus on boolean", "-true", value.Null(), "unary - only supported on numbers"},
		{"unary plus on array", "+[]", value.Null(), "unary + only supported on numbers"},
		{"unary minus on object", "-{}", value.Null(), "invalid kind"},

		// Property access errors
		{"missing property", "obj.missing", value.Null(), "attribute not found"},
		{"property on null", "nullValue.property", value.Null(), "attribute access works for object or array, not null"},
		{"property on number", "num.property", value.Null(), "attribute access works for object or array, not number"},
		{"property on string", "str.property", value.Null(), "string requires number key not string"},
		{"property on boolean", "bool.property", value.Null(), "attribute access works for object or array, not bool"},
		{"nested missing property", "obj.exists.missing", value.Null(), "string requires number key not string"},

		// Array access errors
		{"array index out of bounds", "arr[10]", value.Null(), "array index out of range"},
		{"negative array index", "arr[-1]", value.Null(), "array index out of range"},
		{"array index with string", "arr['hello']", value.Null(), "array requires number key not string"},
		{"array index with float", "arr[1.5]", value.Null(), "1.5 cannot be represented as integer"},

		// Object key errors
		{"non-string object key", "{123: 'value'}", value.Null(), "must evaluate to string"},
		{"computed non-string key", "{(42): 'value'}", value.Null(), "must evaluate to string"},
		{"computed null key", "{(nullValue): 'value'}", value.Null(), "must evaluate to string"},

		// Function call errors
		{"call on array", "[1, 2]()", value.Null(), "cannot call on type array"},
		{"call on object", "{}()", value.Null(), "cannot call"},
		{"function as value error", "fn", value.Null(), "cannot use function as value"},
		{"function in object error", "{f: fn}", value.Null(), "cannot use function as value"},

		// Identifier errors
		{"unknown identifier", "unknown", value.Null(), "attribute not found"},
		{"unknown in expression", "5 + unknown", value.Null(), "attribute not found"},
		{"unknown property chain", "unknown.property", value.Null(), "attribute not found"},

		// Special OR behavior with errors (should NOT propagate error)
		{"or with missing property should error", "obj.missing || 'default'", value.Null(), "attribute not found"},
		{"or with out of bounds should error", "arr[999] || 'default'", value.Null(), "array index out of range"},

		// Errors in complex expressions
		{"error in nested expression", "(5 + unknown) * 2", value.Null(), "attribute not found"},
		{"error in array element", "[1, 2, unknown]", value.Null(), "attribute not found"},
		{"error in object value", `{"key": unknown}`, value.Null(), "attribute not found"},
		{"error in function argument", "fn(unknown)", value.Null(), "attribute not found"},

		// Multiple potential errors (first one wins)
		{"multiple errors", "unknown1 + unknown2", value.Null(), "attribute not found"},
		{"error in left operand", "unknown + 5", value.Null(), "attribute not found"},
	}

	env := value.MustMap(
		value.String("obj"), value.MustMap(
			value.String("exists"), value.String("value"),
		),
		value.String("arr"), value.NewList(value.Number(1), value.Number(2), value.Number(3)),
		value.String("value"), value.Number(10),
		value.String("zero"), value.Number(0),
		value.String("num"), value.Number(42),
		value.String("str"), value.String("hello"),
		value.String("bool"), value.Bool(true),
		value.String("nullValue"), value.Null(),
		value.String("fn"), value.Func(func(v ...value.Value) (value.Value, error) {
			return value.String("result"), nil
		}),
	)

	for _, tc := range tests {
		t.Run(tc.Name, tc.test(env))
	}
}
