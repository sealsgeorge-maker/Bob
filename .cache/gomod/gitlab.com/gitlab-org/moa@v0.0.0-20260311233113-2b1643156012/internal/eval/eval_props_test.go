package eval

import (
	"testing"

	"gitlab.com/gitlab-org/moa/value"
)

func TestEval_PropertyAccess(t *testing.T) {
	tests := []testCase{
		// Dot notation
		{"simple dot access", "obj.name", value.String("test"), ""},
		{"nested dot access", "obj.nested.value", value.Number(42), ""},
		{"deeply nested dot", "obj.nested.deep.value", value.String("found"), ""},
		{"dot access on array element", "users[0].name", value.String("Alice"), ""},

		// Bracket notation with strings
		{"bracket with string literal", "obj['name']", value.String("test"), ""},
		{"bracket with double quotes", `obj["name"]`, value.String("test"), ""},
		{"bracket nested", "obj['nested']['value']", value.Number(42), ""},

		// Bracket notation with numbers (arrays)
		{"array bracket access", "arr[0]", value.Number(1), ""},
		{"array bracket nested", "matrix[1][0]", value.Number(3), ""},
		{"array of objects", "users[1].age", value.Number(25), ""},

		// Computed property access
		{"bracket with identifier", "obj[key]", value.String("test"), ""},
		{"bracket with expression", "obj['na' + 'me']", value.String("test"), ""},
		{"bracket with computed index", "arr[1 + 1]", value.Number(3), ""},

		// Chained access
		{"chain dot and bracket", "obj.nested['value']", value.Number(42), ""},
		{"chain bracket and dot", "obj['nested'].value", value.Number(42), ""},
		{"long chain", "data.items[0].properties['id']", value.Number(100), ""},
		{"mixed chain complex", "users[0].addresses[0].city", value.String("NYC"), ""},

		// Access on literals
		{"property on object literal", `{"x": 5}.x`, value.Number(5), ""},
		{"index on array literal", "[10, 20, 30][1]", value.Number(20), ""},
		{"chain on literal", `{"arr": [1, 2, 3]}.arr[2]`, value.Number(3), ""},

		// Access in expressions
		{"property in arithmetic", "obj.nested.value + 8", value.Number(50), ""},
		{"property in comparison", "obj.nested.value > 40", value.Bool(true), ""},
		{"property in concatenation", "'Value: ' + obj.nested.deep.value", value.String("Value: found"), ""},
		{"property in logical", "obj.nested.value && true", value.Bool(true), ""},

		// Error cases - missing properties
		{"missing property", "obj.missing", value.Null(), "attribute not found"},
		{"missing nested property", "obj.nested.missing", value.Null(), "attribute not found"},
		{"missing bracket property", "obj['missing']", value.Null(), "attribute not found"},

		// Error cases - invalid access
		{"property on number", "num.property", value.Null(), "attribute access works for object or array, not number"},
		{"property on string", "str.property", value.Null(), "string requires number key not string"},
		{"property on boolean", "bool.property", value.Null(), "attribute access works for object or array, not bool"},
		{"property on null", "nullValue.property", value.Null(), "attribute access works for object or array, not null"},
		{"property on array (non-index)", "arr.length", value.Null(), "array requires number key not string"},

		// Error cases - invalid indices
		{"array index out of bounds", "arr[10]", value.Null(), "array index out of range"},
		{"negative array index", "arr[-1]", value.Null(), "array index out of range"},
		{"non-number array index", "arr['hello']", value.Null(), "array requires number key not string"},
		{"float array index", "arr[1.5]", value.Null(), "1.5 cannot be represented as integer"},

		// Error cases - indexing non-indexable
		{"index on number", "num[0]", value.Null(), "attribute access works for object or array, not number"},
		{"index on boolean", "bool[0]", value.Null(), "attribute access works for object or array, not bool"},
		{"index on null", "nullValue[0]", value.Null(), "attribute access works for object or array, not null"},
	}

	env := value.MustMap(
		value.String("obj"), value.MustMap(
			value.String("name"), value.String("test"),
			value.String("nested"), value.MustMap(
				value.String("value"), value.Number(42),
				value.String("deep"), value.MustMap(
					value.String("value"), value.String("found"),
				),
			),
		),
		value.String("arr"), value.NewList(value.Number(1), value.Number(2), value.Number(3)),
		value.String("matrix"), value.NewList(
			value.NewList(value.Number(1), value.Number(2)),
			value.NewList(value.Number(3), value.Number(4)),
		),
		value.String("users"), value.NewList(
			value.MustMap(
				value.String("name"), value.String("Alice"),
				value.String("age"), value.Number(30),
				value.String("addresses"), value.NewList(
					value.MustMap(value.String("city"), value.String("NYC")),
				),
			),
			value.MustMap(
				value.String("name"), value.String("Bob"),
				value.String("age"), value.Number(25),
			),
		),
		value.String("data"), value.MustMap(
			value.String("items"), value.NewList(
				value.MustMap(
					value.String("properties"), value.MustMap(
						value.String("id"), value.Number(100),
					),
				),
			),
		),
		value.String("key"), value.String("name"),
		value.String("num"), value.Number(42),
		value.String("str"), value.String("hello"),
		value.String("bool"), value.Bool(true),
		value.String("nullValue"), value.Null(),
	)

	for _, tc := range tests {
		t.Run(tc.Name, tc.test(env))
	}
}
