package eval

import (
	"testing"

	"gitlab.com/gitlab-org/moa/value"
)

func TestEval_Comparisons(t *testing.T) {
	tests := []testCase{
		// Equality
		{"number equality true", "5 == 5", value.Bool(true), ""},
		{"number equality false", "5 == 6", value.Bool(false), ""},
		{"string equality true", "'hello' == 'hello'", value.Bool(true), ""},
		{"string equality false", "'hello' == 'world'", value.Bool(false), ""},
		{"boolean equality true", "true == true", value.Bool(true), ""},
		{"boolean equality false", "true == false", value.Bool(false), ""},
		{"null equality", "null == null", value.Bool(true), ""},
		{"null not equal to number", "null == 0", value.Bool(false), ""},
		{"null not equal to empty string", "null == ''", value.Bool(false), ""},
		{"null not equal to false", "null == false", value.Bool(false), ""},
		{"null not equal to empty array", "null == []", value.Bool(false), ""},
		{"null not equal to empty object", "null == {}", value.Bool(false), ""},

		// Inequality
		{"number inequality true", "5 != 6", value.Bool(true), ""},
		{"number inequality false", "5 != 5", value.Bool(false), ""},
		{"string inequality", "'hello' != 'world'", value.Bool(true), ""},
		{"boolean inequality", "true != false", value.Bool(true), ""},
		{"arrays not equal", "[1, 2] != [1, 3]", value.Bool(true), ""},
		{"objects not equal", `{"a": 1} != {"a": 2}`, value.Bool(true), ""},

		// Less than
		{"number less than true", "5 < 10", value.Bool(true), ""},
		{"number less than false", "10 < 5", value.Bool(false), ""},
		{"number less than equal", "5 < 5", value.Bool(false), ""},
		{"string less than true", "'abc' < 'def'", value.Bool(true), ""},
		{"string less than false", "'xyz' < 'abc'", value.Bool(false), ""},
		{"boolean less than", "false < true", value.Bool(true), ""},

		// Less than or equal
		{"number less than or equal true", "5 <= 10", value.Bool(true), ""},
		{"number less than or equal equal", "5 <= 5", value.Bool(true), ""},
		{"number less than or equal false", "10 <= 5", value.Bool(false), ""},
		{"string less than or equal", "'abc' <= 'abc'", value.Bool(true), ""},

		// Greater than
		{"number greater than true", "10 > 5", value.Bool(true), ""},
		{"number greater than false", "5 > 10", value.Bool(false), ""},
		{"number greater than equal", "5 > 5", value.Bool(false), ""},
		{"string greater than true", "'xyz' > 'abc'", value.Bool(true), ""},
		{"string greater than false", "'abc' > 'xyz'", value.Bool(false), ""},

		// Greater than or equal
		{"number greater than or equal true", "10 >= 5", value.Bool(true), ""},
		{"number greater than or equal equal", "5 >= 5", value.Bool(true), ""},
		{"number greater than or equal false", "5 >= 10", value.Bool(false), ""},
		{"string greater than or equal", "'xyz' >= 'xyz'", value.Bool(true), ""},

		// Number edge cases
		{"integer equals float", "5 == 5.0", value.Bool(true), ""},
		{"zero equals negative zero", "0 == -0", value.Bool(true), ""},
		{"positive not equal negative", "5 == -5", value.Bool(false), ""},

		// String edge cases
		{"empty strings equal", "'' == ''", value.Bool(true), ""},
		{"case sensitive", "'Hello' == 'hello'", value.Bool(false), ""},
		{"single vs double quotes equal", "'test' == \"test\"", value.Bool(true), ""},
		{"unicode strings equal", "'café' == 'café'", value.Bool(true), ""},
		{"different unicode not equal", "'café' == 'cafe'", value.Bool(false), ""},

		// Cross-type comparisons
		{"number vs string equality", "5 == '5'", value.Bool(false), ""},
		{"boolean vs number equality", "true == 1", value.Bool(false), ""},
		{"boolean vs string equality", "false == 'false'", value.Bool(false), ""},
		{"number vs array", "1 == [1]", value.Bool(false), ""},
		{"string vs array", "'hello' == ['hello']", value.Bool(false), ""},
		{"array vs object", "[] == {}", value.Bool(false), ""},

		// Array equality (deep comparison)
		{"empty arrays equal", "[] == []", value.Bool(true), ""},
		{"arrays with same elements equal", "[1, 2, 3] == [1, 2, 3]", value.Bool(true), ""},
		{"arrays with different elements not equal", "[1, 2] == [1, 3]", value.Bool(false), ""},
		{"arrays with different lengths not equal", "[1, 2] == [1, 2, 3]", value.Bool(false), ""},
		{"array order matters", "[1, 2, 3] == [3, 2, 1]", value.Bool(false), ""},
		{"nested arrays equal", "[[1, 2], [3, 4]] == [[1, 2], [3, 4]]", value.Bool(true), ""},
		{"nested arrays different", "[[1, 2], [3, 4]] == [[1, 2], [3, 5]]", value.Bool(false), ""},
		{"mixed type arrays equal", "[1, 'a', true] == [1, 'a', true]", value.Bool(true), ""},
		{"mixed type arrays different", "[1, 'a', true] == [1, 'a', false]", value.Bool(false), ""},

		// Object equality (deep comparison)
		{"empty objects equal", "{} == {}", value.Bool(true), ""},
		{"objects with same properties equal", `{"a": 1, "b": 2} == {"a": 1, "b": 2}`, value.Bool(true), ""},
		{"objects with different property order equal", `{"a": 1, "b": 2} == {"b": 2, "a": 1}`, value.Bool(true), ""},
		{"objects with different values not equal", `{"a": 1} == {"a": 2}`, value.Bool(false), ""},
		{"objects with different keys not equal", `{"a": 1} == {"b": 1}`, value.Bool(false), ""},
		{"object subset not equal", `{"a": 1, "b": 2} == {"a": 1}`, value.Bool(false), ""},
		{"nested objects equal", `{"x": {"y": 1}} == {"x": {"y": 1}}`, value.Bool(true), ""},
		{"nested objects different", `{"x": {"y": 1}} == {"x": {"y": 2}}`, value.Bool(false), ""},
		{"object with array value", `{"arr": [1, 2]} == {"arr": [1, 2]}`, value.Bool(true), ""},
		{"object with different array", `{"arr": [1, 2]} == {"arr": [1, 3]}`, value.Bool(false), ""},

		// Complex nested structures
		{"complex equal structures", `{"users": [{"name": "Alice", "age": 30}], "count": 1} == {"users": [{"name": "Alice", "age": 30}], "count": 1}`, value.Bool(true), ""},
		{"complex different structures", `{"users": [{"name": "Alice", "age": 30}], "count": 1} == {"users": [{"name": "Alice", "age": 31}], "count": 1}`, value.Bool(false), ""},

		// Chained comparisons
		{"multiple comparisons", "1 < 2 && 2 < 3", value.Bool(true), ""},
		{"equality chain", "5 == 5 && 5 != 6", value.Bool(true), ""},
	}

	for _, tc := range tests {
		t.Run(tc.Name, tc.test(value.MustMap()))
	}
}
