package eval

import (
	"testing"

	"gitlab.com/gitlab-org/moa/value"
)

func TestEval_EqualitySemantics(t *testing.T) {
	tests := []testCase{
		// Null equality
		{"null equals null", "null == null", value.Bool(true), ""},
		{"null not equal to zero", "null == 0", value.Bool(false), ""},
		{"null not equal to false", "null == false", value.Bool(false), ""},
		{"null not equal to empty string", "null == ''", value.Bool(false), ""},
		{"null not equal to empty array", "null == []", value.Bool(false), ""},
		{"null not equal to empty object", "null == {}", value.Bool(false), ""},

		// Boolean equality
		{"true equals true", "true == true", value.Bool(true), ""},
		{"false equals false", "false == false", value.Bool(true), ""},
		{"true not equal false", "true == false", value.Bool(false), ""},
		{"boolean not equal number", "true == 1", value.Bool(false), ""},
		{"boolean not equal string", "false == 'false'", value.Bool(false), ""},

		// Number equality
		{"same numbers equal", "42 == 42", value.Bool(true), ""},
		{"different numbers not equal", "42 == 43", value.Bool(false), ""},
		{"integer equals float", "5 == 5.0", value.Bool(true), ""},
		{"zero equals negative zero", "0 == -0", value.Bool(true), ""},
		{"positive not equal negative", "5 == -5", value.Bool(false), ""},
		{"number not equal string", "42 == '42'", value.Bool(false), ""},

		// String equality (UTF-8 byte comparison)
		{"same strings equal", "'hello' == 'hello'", value.Bool(true), ""},
		{"different strings not equal", "'hello' == 'world'", value.Bool(false), ""},
		{"empty strings equal", "'' == ''", value.Bool(true), ""},
		{"case sensitive", "'Hello' == 'hello'", value.Bool(false), ""},
		{"unicode strings equal", "'café' == 'café'", value.Bool(true), ""},
		{"different unicode not equal", "'café' == 'cafe'", value.Bool(false), ""},
		{"single vs double quotes equal", "'test' == \"test\"", value.Bool(true), ""},

		// Array equality (deep comparison)
		{"empty arrays equal", "[] == []", value.Bool(true), ""},
		{"same arrays equal", "[1, 2, 3] == [1, 2, 3]", value.Bool(true), ""},
		{"different elements not equal", "[1, 2, 3] == [1, 2, 4]", value.Bool(false), ""},
		{"different lengths not equal", "[1, 2] == [1, 2, 3]", value.Bool(false), ""},
		{"different order not equal", "[1, 2, 3] == [3, 2, 1]", value.Bool(false), ""},
		{"nested arrays equal", "[[1, 2], [3, 4]] == [[1, 2], [3, 4]]", value.Bool(true), ""},
		{"nested arrays different", "[[1, 2], [3, 4]] == [[1, 2], [3, 5]]", value.Bool(false), ""},
		{"mixed type arrays equal", "[1, 'a', true] == [1, 'a', true]", value.Bool(true), ""},
		{"mixed type arrays different", "[1, 'a', true] == [1, 'a', false]", value.Bool(false), ""},

		// Object equality (deep comparison, order irrelevant)
		{"empty objects equal", "{} == {}", value.Bool(true), ""},
		{"same objects equal", `{"a": 1, "b": 2} == {"a": 1, "b": 2}`, value.Bool(true), ""},
		{"different order equal", `{"a": 1, "b": 2} == {"b": 2, "a": 1}`, value.Bool(true), ""},
		{"different values not equal", `{"a": 1, "b": 2} == {"a": 1, "b": 3}`, value.Bool(false), ""},
		{"different keys not equal", `{"a": 1} == {"b": 1}`, value.Bool(false), ""},
		{"subset not equal", `{"a": 1, "b": 2} == {"a": 1}`, value.Bool(false), ""},
		{"nested objects equal", `{"x": {"y": 1}} == {"x": {"y": 1}}`, value.Bool(true), ""},
		{"nested objects different", `{"x": {"y": 1}} == {"x": {"y": 2}}`, value.Bool(false), ""},
		{"object with array value", `{"arr": [1, 2]} == {"arr": [1, 2]}`, value.Bool(true), ""},
		{"object with different array", `{"arr": [1, 2]} == {"arr": [1, 3]}`, value.Bool(false), ""},

		// Cross-type inequality
		{"string not equal number", "'5' == 5", value.Bool(false), ""},
		{"array not equal object", "[] == {}", value.Bool(false), ""},
		{"number not equal array", "1 == [1]", value.Bool(false), ""},
		{"string not equal array", "'hello' == ['hello']", value.Bool(false), ""},

		// Inequality operator
		{"not equal works correctly", "5 != 6", value.Bool(true), ""},
		{"not equal with equal values", "5 != 5", value.Bool(false), ""},
		{"arrays not equal", "[1, 2] != [1, 3]", value.Bool(true), ""},
		{"objects not equal", `{"a": 1} != {"a": 2}`, value.Bool(true), ""},

		// Comparing complex nested structures
		{"complex equal structures", `{"users": [{"name": "Alice", "age": 30}], "count": 1} == {"users": [{"name": "Alice", "age": 30}], "count": 1}`, value.Bool(true), ""},
		{"complex different structures", `{"users": [{"name": "Alice", "age": 30}], "count": 1} == {"users": [{"name": "Alice", "age": 31}], "count": 1}`, value.Bool(false), ""},
	}

	for _, tc := range tests {
		t.Run(tc.Name, tc.test(value.MustMap()))
	}
}
