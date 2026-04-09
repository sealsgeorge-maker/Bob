package eval

import (
	"testing"

	"gitlab.com/gitlab-org/moa/value"
)

func TestEval_Precedence(t *testing.T) {
	tests := []testCase{
		// Basic precedence - multiplication before addition
		{"mult before add", "2 + 3 * 4", value.Number(14), ""},
		{"add before mult with parens", "(2 + 3) * 4", value.Number(20), ""},
		{"mult before sub", "10 - 2 * 3", value.Number(4), ""},

		// Division and multiplication same precedence (left to right)
		{"mult then div", "12 * 3 / 4", value.Number(9), ""},
		{"div then mult", "12 / 3 * 4", value.Number(16), ""},
		{"div then div", "100 / 10 / 2", value.Number(5), ""},

		// Modulo same precedence as mult/div
		{"modulo with mult", "10 % 3 * 2", value.Number(2), ""},
		{"mult with modulo", "10 * 3 % 7", value.Number(2), ""},

		// Addition and subtraction same precedence (left to right)
		{"add then sub", "10 + 5 - 3", value.Number(12), ""},
		{"sub then add", "10 - 5 + 3", value.Number(8), ""},

		// Comparison lower precedence than arithmetic
		{"comparison after arithmetic", "5 + 3 > 7", value.Bool(true), ""},
		{"comparison with both sides arithmetic", "2 * 3 < 5 + 2", value.Bool(true), ""},
		{"equality with arithmetic", "10 - 5 == 2 + 3", value.Bool(true), ""},

		// Logical AND lower than comparison
		{"and with comparisons", "5 > 3 && 10 < 20", value.Bool(true), ""},
		{"and short circuit with comparison", "false && 5 > 10", value.Bool(false), ""},

		// Logical OR lower than AND
		{"or with and", "false || true && false", value.Bool(false), ""},
		{"or and and mixed", "true && false || true", value.Bool(true), ""},
		{"complex logical", "false || false && true || true", value.Bool(true), ""},

		// Unary operators higher precedence
		{"unary minus with mult", "-5 * 2", value.Number(-10), ""},
		{"unary not with comparison", "!false && true", value.Bool(true), ""},
		{"unary plus with add", "+5 + 3", value.Number(8), ""},

		// Parentheses override all precedence
		{"parens override mult", "(2 + 3) * (4 + 1)", value.Number(25), ""},
		{"nested parens", "((2 + 3) * 4) + 1", value.Number(21), ""},
		{"parens with logical", "(true || false) && (false || true)", value.Bool(true), ""},

		// String concatenation same precedence as addition
		{"string concat before comparison", "'a' + 'b' == 'ab'", value.Bool(true), ""},
		{"multiple string concat", "'a' + 'b' + 'c'", value.String("abc"), ""},

		// Property access and function calls highest precedence
		{"property access before arithmetic", "obj.x + obj.y", value.Number(30), ""},
		{"function call before arithmetic", "double(5) + 10", value.Number(20), ""},
		{"chained property access", "obj.nested.value * 2", value.Number(20), ""},
		{"array index before arithmetic", "arr[0] + arr[1]", value.Number(3), ""},

		// Complex mixed precedence
		{"all operators mixed", "2 + 3 * 4 > 10 && 5 < 8 || false", value.Bool(true), ""},
		{"arithmetic comparison logical", "10 - 5 == 5 && 2 * 3 == 6", value.Bool(true), ""},
		{"with parentheses complex", "(5 + 3) * 2 - 4 / 2 > 10", value.Bool(true), ""},
		{"unary with complex", "!(5 > 3) || 10 < 20 && 1 == 1", value.Bool(true), ""},

		// Real-world-like expressions
		{"environment specific config", `(job.CI_COMMIT_REF_NAME == "main" && 5) || 2`, value.Number(2), ""},
		{"conditional with arithmetic", "(level > 5 && level < 10) || level == 1", value.Bool(false), ""},
	}

	env := value.MustMap(
		value.String("obj"), value.MustMap(
			value.String("x"), value.Number(10),
			value.String("y"), value.Number(20),
			value.String("nested"), value.MustMap(
				value.String("value"), value.Number(10),
			),
		),
		value.String("arr"), value.NewList(value.Number(1), value.Number(2), value.Number(3)),
		value.String("double"), value.Func(func(v ...value.Value) (value.Value, error) {
			val, err := v[0].Float()
			if err != nil {
				return value.Null(), err
			}

			return value.Number(val * 2), nil
		}),
		value.String("job"), value.MustMap(
			value.String("CI_COMMIT_REF_NAME"), value.String("develop"),
		),
		value.String("level"), value.Number(3),
	)

	for _, tc := range tests {
		t.Run(tc.Name, tc.test(env))
	}
}
