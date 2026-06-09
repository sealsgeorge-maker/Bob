package eval

import (
	"testing"

	"gitlab.com/gitlab-org/moa/value"
)

func TestEval_Arithmetic(t *testing.T) {
	tests := []testCase{
		// Basic operations
		{"addition", "5 + 3", value.Number(8), ""},
		{"subtraction", "10 - 4", value.Number(6), ""},
		{"multiplication", "6 * 7", value.Number(42), ""},
		{"division", "15 / 3", value.Number(5), ""},
		{"modulo", "17 % 5", value.Number(2), ""},

		// Integer and float mixing
		{"int plus float", "5 + 2.5", value.Number(7.5), ""},
		{"float times int", "3.5 * 2", value.Number(7), ""},
		{"division yielding float", "7 / 2", value.Number(3.5), ""},

		// Unary operators
		{"unary plus on positive", "+42", value.Number(42), ""},
		{"unary plus on negative", "+-42", value.Number(-42), ""},
		{"unary minus on positive", "-42", value.Number(-42), ""},
		{"unary minus on negative", "--42", value.Number(42), ""},
		{"multiple unary operators", "---5", value.Number(-5), ""},
		{"unary plus and minus", "-+10", value.Number(-10), ""},

		// Operator precedence
		{"multiplication before addition", "2 + 3 * 4", value.Number(14), ""},
		{"division before subtraction", "20 - 12 / 3", value.Number(16), ""},
		{"left to right for same precedence", "100 / 10 / 2", value.Number(5), ""},
		{"modulo same precedence as multiplication", "15 % 4 * 2", value.Number(6), ""},

		// Parentheses
		{"parentheses override precedence", "(2 + 3) * 4", value.Number(20), ""},
		{"nested parentheses", "((5 + 3) * 2) - 4", value.Number(12), ""},
		{"parentheses with division", "100 / (5 + 5)", value.Number(10), ""},

		// Complex expressions
		{"all operations mixed", "2 + 3 * 4 - 10 / 2 + 8 % 3", value.Number(11), ""},
		{"expression from spec", "4 * 8 / 4 - 2 + 1 / 2", value.Number(6.5), ""},
		{"expression with parentheses from spec", "4 * 8 / (4 - 2) + 1 / 2", value.Number(16.5), ""},

		// Modulo edge cases
		{"modulo with zero dividend", "0 % 5", value.Number(0), ""},
		{"modulo larger divisor", "3 % 10", value.Number(3), ""},
		{"modulo with negatives", "-10 % 3", value.Number(-1), ""},
		{"modulo both negative", "-10 % -3", value.Number(-1), ""},
		{"modulo result is zero", "12 % 4", value.Number(0), ""},

		// Zero handling
		{"addition with zero", "42 + 0", value.Number(42), ""},
		{"multiplication by zero", "42 * 0", value.Number(0), ""},
		{"zero divided by number", "0 / 42", value.Number(0), ""},

		// Floating point edge cases
		{"very small float addition", "0.1 + 0.2", value.Number(0.30000000000000004), ""}, // IEEE 754 precision
		{"large number arithmetic", "999999999999999 + 1", value.Number(1000000000000000), ""},

		// Error cases
		{"division by zero", "42 / 0", value.Null(), "division by zero"},
		{"modulo by zero", "42 % 0", value.Null(), "division by zero"},
		{"division by zero in complex expression", "10 + 5 / 0 - 3", value.Null(), "division by zero"},
		{"unary plus on non-number", "+'hello'", value.Null(), "unary + only supported on numbers"},
		{"unary minus on non-number", "-'hello'", value.Null(), "unary - only supported on numbers"},
		{"addition type mismatch", "5 + 'hello'", value.Null(), "number + string unsupported"},
		{"subtraction type mismatch", "'hello' - 5", value.Null(), "string - number unsupported"},
		{"multiplication type mismatch", "3 * true", value.Null(), "number * bool unsupported"},
	}

	for _, tc := range tests {
		t.Run(tc.Name, tc.test(value.MustMap()))
	}
}
