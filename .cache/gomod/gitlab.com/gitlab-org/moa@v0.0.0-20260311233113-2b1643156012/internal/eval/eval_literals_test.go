package eval

import (
	"testing"

	"gitlab.com/gitlab-org/moa/value"
)

func TestEval_Literals(t *testing.T) {
	tests := []testCase{
		// Null
		{"null literal", "null", value.Null(), ""},

		// Booleans
		{"true literal", "true", value.Bool(true), ""},
		{"false literal", "false", value.Bool(false), ""},

		// Integer literals
		{"zero", "0", value.Number(0), ""},
		{"positive integer", "42", value.Number(42), ""},
		{"large integer", "999999999", value.Number(999999999), ""},
		{"integer with leading zeros", "0007", value.Number(7), ""},

		// Floating-point literals
		{"simple float", "3.14", value.Number(3.14), ""},
		{"float starting with zero", "0.5", value.Number(0.5), ""},
		{"float ending with zero", "1.0", value.Number(1.0), ""},
		{"many decimal places", "3.141592653589793", value.Number(3.141592653589793), ""},

		// Scientific notation
		{"positive exponent lowercase", "1e5", value.Number(100000), ""},
		{"positive exponent uppercase", "1E5", value.Number(100000), ""},
		{"negative exponent", "1e-5", value.Number(0.00001), ""},
		{"explicit positive exponent", "1e+5", value.Number(100000), ""},
		{"float with exponent", "2.5e3", value.Number(2500), ""},
		{"float with negative exponent", "2.5e-3", value.Number(0.0025), ""},

		// Single-quoted strings (raw)
		{"empty single-quoted string", "''", value.String(""), ""},
		{"simple single-quoted string", "'hello'", value.String("hello"), ""},
		{"single-quoted with spaces", "'hello world'", value.String("hello world"), ""},
		{"single-quoted with escaped quote", "'it\\'s'", value.String("it's"), ""},
		{"single-quoted with escaped backslash", "'path\\\\to\\\\file'", value.String("path\\to\\file"), ""},
		{"single-quoted preserves template syntax", "'${{ foo }}'", value.String("${{ foo }}"), ""},
		{"single-quoted with unicode", "'hello 世界'", value.String("hello 世界"), ""},

		// Double-quoted strings (with escape sequences)
		{"empty double-quoted string", `""`, value.String(""), ""},
		{"simple double-quoted string", `"hello"`, value.String("hello"), ""},
		{"double-quoted with spaces", `"hello world"`, value.String("hello world"), ""},
		{"double-quoted with escaped quote", `"she said \"hi\""`, value.String(`she said "hi"`), ""},
		{"escaped newline", `"line1\nline2"`, value.String("line1\nline2"), ""},
		{"escaped tab", `"col1\tcol2"`, value.String("col1\tcol2"), ""},
		{"escaped carriage return", `"line1\rline2"`, value.String("line1\rline2"), ""},
		{"escaped backslash", `"path\\to\\file"`, value.String("path\\to\\file"), ""},
		{"escaped forward slash", `"http:\/\/"`, value.String("http://"), ""},
		{"escaped alert", `"\a"`, value.String("\a"), ""},
		{"escaped backspace", `"\b"`, value.String("\b"), ""},
		{"escaped form feed", `"\f"`, value.String("\f"), ""},
		{"escaped vertical tab", `"\v"`, value.String("\v"), ""},
		{"escaped template", `"\${{ 'hi' }}"`, value.String("${{ 'hi' }}"), ""},
		{"multiple escapes", `"a\nb\tc\rd"`, value.String("a\nb\tc\rd"), ""},
		{"double-quoted with unicode", `"hello 世界"`, value.String("hello 世界"), ""},

		// Array literals
		{"empty array", "[]", value.NewList(), ""},
		{"array with one element", "[1]", value.NewList(value.Number(1)), ""},
		{"array with numbers", "[1, 2, 3]", value.NewList(value.Number(1), value.Number(2), value.Number(3)), ""},
		{"array with mixed types", "[1, 'hello', true, null]", value.NewList(value.Number(1), value.String("hello"), value.Bool(true), value.Null()), ""},
		{"array with trailing comma", "[1, 2, 3,]", value.NewList(value.Number(1), value.Number(2), value.Number(3)), ""},
		{"nested array", "[[1, 2], [3, 4]]", value.NewList(value.NewList(value.Number(1), value.Number(2)), value.NewList(value.Number(3), value.Number(4))), ""},

		// Object literals
		{"empty object", "{}", value.MustMap(), ""},
		{"object with one property", `{"foo": "bar"}`, value.MustMap(value.String("foo"), value.String("bar")), ""},
		{"object with multiple properties", `{"name": "John", "age": 30}`, value.MustMap(value.String("name"), value.String("John"), value.String("age"), value.Number(30)), ""},
		{"object with mixed value types", `{"str": "hello", "num": 42, "bool": true, "null": null}`, value.MustMap(value.String("str"), value.String("hello"), value.String("num"), value.Number(42), value.String("bool"), value.Bool(true), value.String("null"), value.Null()), ""},
		{"object with trailing comma", `{"foo": "bar",}`, value.MustMap(value.String("foo"), value.String("bar")), ""},
		{"nested object", `{"outer": {"inner": 42}}`, value.MustMap(value.String("outer"), value.MustMap(value.String("inner"), value.Number(42))), ""},
		{"object with array value", `{"items": [1, 2, 3]}`, value.MustMap(value.String("items"), value.NewList(value.Number(1), value.Number(2), value.Number(3))), ""},
	}

	for _, tc := range tests {
		t.Run(tc.Name, tc.test(value.MustMap()))
	}
}
