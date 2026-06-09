package eval

import (
	"testing"

	"gitlab.com/gitlab-org/moa/value"
)

func TestEval_Truthiness(t *testing.T) {
	tests := []testCase{
		// Falsy values
		{"false is falsy", "!false", value.Bool(true), ""},
		{"null is falsy", "!null", value.Bool(true), ""},
		{"zero is falsy", "!0", value.Bool(true), ""},
		{"empty string is falsy", "!''", value.Bool(true), ""},
		{"empty array is falsy", "![]", value.Bool(true), ""},
		{"empty object is falsy", "!{}", value.Bool(true), ""},

		// Truthy values
		{"true is truthy", "!true", value.Bool(false), ""},
		{"positive number is truthy", "!1", value.Bool(false), ""},
		{"negative number is truthy", "!-1", value.Bool(false), ""},
		{"non-empty string is truthy", "!'hello'", value.Bool(false), ""},
		{"non-empty array is truthy", "![1]", value.Bool(false), ""},
		{"non-empty object is truthy", `!{"a": 1}`, value.Bool(false), ""},
		{"float is truthy", "!0.1", value.Bool(false), ""},

		// Double negation returns boolean
		{"double not false", "!!false", value.Bool(false), ""},
		{"double not null", "!!null", value.Bool(false), ""},
		{"double not zero", "!!0", value.Bool(false), ""},
		{"double not empty string", "!!''", value.Bool(false), ""},
		{"double not empty array", "!![]", value.Bool(false), ""},
		{"double not empty object", "!!{}", value.Bool(false), ""},
		{"double not true", "!!true", value.Bool(true), ""},
		{"double not number", "!!42", value.Bool(true), ""},
		{"double not string", "!!'hello'", value.Bool(true), ""},
		{"double not array", "!![1, 2]", value.Bool(true), ""},
		{"double not object", `!!{"x": 1}`, value.Bool(true), ""},
	}

	for _, tc := range tests {
		t.Run(tc.Name, tc.test(value.MustMap()))
	}
}

func TestEval_LogicalOperators(t *testing.T) {
	tests := []testCase{
		// Logical AND - short circuit
		{"and both true", "true && true", value.Bool(true), ""},
		{"and first false", "false && true", value.Bool(false), ""},
		{"and second false", "true && false", value.Bool(false), ""},
		{"and both false", "false && false", value.Bool(false), ""},
		{"and returns first falsy", "0 && 5", value.Number(0), ""},
		{"and returns second when first truthy", "5 && 10", value.Number(10), ""},
		{"and returns last value", "1 && 2 && 3", value.Number(3), ""},
		{"and short circuits on first falsy", "false && ctx.unknown", value.Bool(false), ""},
		{"and with string values", "'hello' && 'world'", value.String("world"), ""},
		{"and with null", "null && 'value'", value.Null(), ""},

		// AND with different types (truthiness-driven)
		{"and with zero", "0 && 'value'", value.Number(0), ""},
		{"and with number", "42 && 'value'", value.String("value"), ""},
		{"and with empty string", "'' && 'value'", value.String(""), ""},
		{"and with empty array", "[] && 'value'", value.NewList(), ""},
		{"and with array", "[1] && 'value'", value.String("value"), ""},
		{"and with empty object", "{} && 'value'", value.MustMap(), ""},
		{"and with object", `{"x": 1} && 'value'`, value.String("value"), ""},

		// Logical OR - short circuit
		{"or both true", "true || true", value.Bool(true), ""},
		{"or first true", "true || false", value.Bool(true), ""},
		{"or second true", "false || true", value.Bool(true), ""},
		{"or both false", "false || false", value.Bool(false), ""},
		{"or returns first truthy", "5 || 0", value.Number(5), ""},
		{"or returns second when first falsy", "0 || 5", value.Number(5), ""},
		{"or returns first truthy in chain", "0 || false || 'hello' || 'world'", value.String("hello"), ""},
		{"or short circuits on first truthy", "true || ctx.unknown", value.Bool(true), ""},
		{"or with string values", "'hello' || 'world'", value.String("hello"), ""},
		{"or with empty string", "'' || 'default'", value.String("default"), ""},
		{"or with null", "null || 'default'", value.String("default"), ""},

		// OR with different types (truthiness-driven)
		{"or with zero", "0 || 'value'", value.String("value"), ""},
		{"or with number", "42 || 'value'", value.Number(42), ""},
		{"or with empty array", "[] || 'value'", value.String("value"), ""},
		{"or with array", "[1] || 'value'", value.NewList(value.Number(1)), ""},
		{"or with empty object", "{} || 'value'", value.String("value"), ""},
		{"or with object", `{"x": 1} || 'value'`, value.MustMap(value.String("x"), value.Number(1)), ""},

		// OR/AND with errors (do NOT suppress LHS errors)
		{"or with missing property errors", "ctx.unknown || 'default'", value.Null(), "attribute not found"},
		{"or with out of bounds errors", "arr[999] || 'default'", value.Null(), "array index out of range"},

		// Combined logical operators
		{"and then or", "true && false || true", value.Bool(true), ""},
		{"or then and", "false || true && false", value.Bool(false), ""},
		{"complex logical expression", "true && (false || true) && true", value.Bool(true), ""},
		{"multiple ands and ors", "1 && 2 || 0 && 3", value.Number(2), ""},

		// Chained logical with truthiness
		{"chain with mixed truthy falsy", "0 || false || 'default'", value.String("default"), ""},
		{"chain all truthy", "1 && 'a' && 'b'", value.String("b"), ""},
		{"chain stops at first falsy", "1 && 0 && 'never'", value.Number(0), ""},
		{"chain stops at first truthy", "false || null || 'found' || 'never'", value.String("found"), ""},

		// Logical operators with comparisons
		{"and with comparison", "5 > 3 && 10 < 20", value.Bool(true), ""},
		{"or with comparison", "5 < 3 || 10 < 20", value.Bool(true), ""},
		{"not with comparison", "!(5 > 10)", value.Bool(true), ""},

		// Real-world patterns
		{"default value pattern", "val || 'default'", value.String("default"), ""},
		{"guard pattern", "hasValue && val.property", value.Bool(false), ""},
		{"multiple defaults", "v1 || v2 || v3 || 'final'", value.String("final"), ""},
	}

	env := value.MustMap(
		value.String("arr"), value.NewList(value.Number(1), value.Number(2)),
		value.String("val"), value.Null(),
		value.String("hasValue"), value.Bool(false),
		value.String("v1"), value.Null(),
		value.String("v2"), value.String(""),
		value.String("v3"), value.Number(0),
	)

	for _, tc := range tests {
		t.Run(tc.Name, tc.test(env))
	}
}
