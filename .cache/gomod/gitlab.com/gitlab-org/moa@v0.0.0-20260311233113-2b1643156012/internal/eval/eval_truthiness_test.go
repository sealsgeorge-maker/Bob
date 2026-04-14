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

		// Truthiness in logical AND
		{"and with falsy left", "false && 'value'", value.Bool(false), ""},
		{"and with truthy left", "true && 'value'", value.String("value"), ""},
		{"and with zero", "0 && 'value'", value.Number(0), ""},
		{"and with number", "42 && 'value'", value.String("value"), ""},
		{"and with empty string", "'' && 'value'", value.String(""), ""},
		{"and with string", "'hello' && 'value'", value.String("value"), ""},
		{"and with null", "null && 'value'", value.Null(), ""},
		{"and with empty array", "[] && 'value'", value.NewList(), ""},
		{"and with array", "[1] && 'value'", value.String("value"), ""},
		{"and with empty object", "{} && 'value'", value.MustMap(), ""},
		{"and with object", `{"x": 1} && 'value'`, value.String("value"), ""},

		// Truthiness in logical OR
		{"or with falsy left", "false || 'value'", value.String("value"), ""},
		{"or with truthy left", "true || 'value'", value.Bool(true), ""},
		{"or with zero", "0 || 'value'", value.String("value"), ""},
		{"or with number", "42 || 'value'", value.Number(42), ""},
		{"or with empty string", "'' || 'value'", value.String("value"), ""},
		{"or with string", "'hello' || 'value'", value.String("hello"), ""},
		{"or with null", "null || 'value'", value.String("value"), ""},
		{"or with empty array", "[] || 'value'", value.String("value"), ""},
		{"or with array", "[1] || 'value'", value.NewList(value.Number(1)), ""},
		{"or with empty object", "{} || 'value'", value.String("value"), ""},
		{"or with object", `{"x": 1} || 'value'`, value.MustMap(value.String("x"), value.Number(1)), ""},

		// Chained logical with truthiness
		{"chain with mixed truthy falsy", "0 || false || 'default'", value.String("default"), ""},
		{"chain all truthy", "1 && 'a' && 'b'", value.String("b"), ""},
		{"chain stops at first falsy", "1 && 0 && 'never'", value.Number(0), ""},
		{"chain stops at first truthy", "false || null || 'found' || 'never'", value.String("found"), ""},

		// Real-world patterns
		{"default value pattern", "value || 'default'", value.String("default"), ""},
		{"guard pattern", "hasValue && value.property", value.Bool(false), ""},
		{"multiple defaults", "v1 || v2 || v3 || 'final'", value.String("final"), ""},
	}

	env := value.MustMap(
		value.String("value"), value.Null(),
		value.String("hasValue"), value.Bool(false),
		value.String("v1"), value.Null(),
		value.String("v2"), value.String(""),
		value.String("v3"), value.Number(0),
	)

	for _, tc := range tests {
		t.Run(tc.Name, tc.test(env))
	}
}
