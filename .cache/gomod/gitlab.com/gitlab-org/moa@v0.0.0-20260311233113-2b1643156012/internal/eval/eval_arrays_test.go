package eval

import (
	"testing"

	"gitlab.com/gitlab-org/moa/value"
)

func TestEval_Arrays(t *testing.T) {
	tests := []testCase{
		// Array construction
		{"empty array", "[]", value.NewList(), ""},
		{"array with one element", "[42]", value.NewList(value.Number(42)), ""},
		{"array with multiple elements", "[1, 2, 3]", value.NewList(value.Number(1), value.Number(2), value.Number(3)), ""},
		{"array with trailing comma", "[1, 2, 3,]", value.NewList(value.Number(1), value.Number(2), value.Number(3)), ""},

		// Mixed type arrays
		{"array with mixed types", "[1, 'hello', true, null]", value.NewList(
			value.Number(1),
			value.String("hello"),
			value.Bool(true),
			value.Null(),
		), ""},
		{"array with expressions", "[1 + 1, 2 * 2, 3 - 1]", value.NewList(
			value.Number(2),
			value.Number(4),
			value.Number(2),
		), ""},

		// Nested arrays
		{"nested array", "[[1, 2], [3, 4]]", value.NewList(value.NewList(
			value.Number(1),
			value.Number(2)),
			value.NewList(value.Number(3), value.Number(4)),
		), ""},
		{"deeply nested array", "[[[1]]]", value.NewList(value.NewList(value.NewList(value.Number(1)))), ""},

		// Array with objects
		{"array of objects", `[{"a": 1}, {"b": 2}]`, value.NewList(
			value.MustMap(value.String("a"), value.Number(1)),
			value.MustMap(value.String("b"), value.Number(2)),
		), ""},

		// Array indexing
		{"index first element", "[10, 20, 30][0]", value.Number(10), ""},
		{"index middle element", "[10, 20, 30][1]", value.Number(20), ""},
		{"index last element", "[10, 20, 30][2]", value.Number(30), ""},
		{"index nested array", "[[1, 2], [3, 4]][0][1]", value.Number(2), ""},
		{"index from identifier", "arr[1]", value.String("banana"), ""},
		{"computed index", "arr[0 + 1]", value.String("banana"), ""},

		// Array in expressions
		{"array element in arithmetic", "[1, 2, 3][1] + 10", value.Number(12), ""},
		{"array element in comparison", "[5, 10, 15][2] > 10", value.Bool(true), ""},
		{"array element in concatenation", "'value: ' + ['a', 'b', 'c'][1]", value.String("value: b"), ""},

		// Array equality
		{"empty arrays equal", "[] == []", value.Bool(true), ""},
		{"same arrays equal", "[1, 2, 3] == [1, 2, 3]", value.Bool(true), ""},
		{"different arrays not equal", "[1, 2] == [1, 3]", value.Bool(false), ""},
		{"different length arrays not equal", "[1, 2] == [1, 2, 3]", value.Bool(false), ""},

		// Error cases
		{"negative index", "[1, 2, 3][-1]", value.Null(), "array index out of range"},
		{"index out of bounds", "[1, 2, 3][5]", value.Null(), "array index out of range"},
		{"index with non-number", "[1, 2, 3]['hello']", value.Null(), " array requires number key not string"},
		{"cannot add arrays", "[1, 2] + [3, 4]", value.Null(), "array + array unsupported"},
		{"cannot call array", "[1, 2]()", value.Null(), "cannot call on type array"},
	}

	env := value.MustMap(
		value.String("arr"), value.NewList(value.String("apple"), value.String("banana"), value.String("cherry")),
	)

	for _, tc := range tests {
		t.Run(tc.Name, tc.test(env))
	}
}
