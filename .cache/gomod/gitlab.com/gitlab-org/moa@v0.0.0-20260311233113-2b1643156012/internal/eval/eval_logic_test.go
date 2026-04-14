package eval

import (
	"testing"

	"gitlab.com/gitlab-org/moa/value"
)

func TestEval_LogicalOperators(t *testing.T) {
	tests := []testCase{
		// Logical NOT
		{"not true", "!true", value.Bool(false), ""},
		{"not false", "!false", value.Bool(true), ""},
		{"not number zero", "!0", value.Bool(true), ""},
		{"not number non-zero", "!1", value.Bool(false), ""},
		{"not empty string", "!''", value.Bool(true), ""},
		{"not non-empty string", "!'hello'", value.Bool(false), ""},
		{"not null", "!null", value.Bool(true), ""},
		{"not empty array", "![]", value.Bool(true), ""},
		{"not non-empty array", "![1]", value.Bool(false), ""},
		{"not empty object", "!{}", value.Bool(true), ""},
		{"not non-empty object", `!{"a": 1}`, value.Bool(false), ""},
		{"double not", "!!true", value.Bool(true), ""},
		{"double not on string", "!!'hello'", value.Bool(true), ""},
		{"double not on empty string", "!!''", value.Bool(false), ""},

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

		// Special OR behavior with missing properties
		{"or with missing property returns default", "ctx.unknown || 'default'", value.Null(), "attribute not found"},
		{"or with out of bounds array returns default", "arr[999] || 'default'", value.Null(), "array index out of range"},

		// Combined logical operators
		{"and then or", "true && false || true", value.Bool(true), ""},
		{"or then and", "false || true && false", value.Bool(false), ""},
		{"complex logical expression", "true && (false || true) && true", value.Bool(true), ""},
		{"multiple ands and ors", "1 && 2 || 0 && 3", value.Number(2), ""},

		// Logical operators with comparisons
		{"and with comparison", "5 > 3 && 10 < 20", value.Bool(true), ""},
		{"or with comparison", "5 < 3 || 10 < 20", value.Bool(true), ""},
		{"not with comparison", "!(5 > 10)", value.Bool(true), ""},
	}

	env := value.MustMap(
		value.String("arr"), value.NewList(value.Number(1), value.Number(2)),
	)

	for _, tc := range tests {
		t.Run(tc.Name, tc.test(env))
	}
}
