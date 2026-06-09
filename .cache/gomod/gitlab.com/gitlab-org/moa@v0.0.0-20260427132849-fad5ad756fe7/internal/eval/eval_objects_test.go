package eval

import (
	"testing"

	"gitlab.com/gitlab-org/moa/value"
)

func TestEval_Objects(t *testing.T) {
	tests := []testCase{
		// Object construction
		{"empty object", "{}", value.MustMap(), ""},
		{"object with one property", `{"name": "Alice"}`, value.MustMap(value.String("name"), value.String("Alice")), ""},
		{"object with multiple properties", `{"name": "Alice", "age": 30}`, value.MustMap(
			value.String("name"), value.String("Alice"),
			value.String("age"), value.Number(30),
		), ""},
		{"object with trailing comma", `{"a": 1, "b": 2,}`, value.MustMap(
			value.String("a"), value.Number(1),
			value.String("b"), value.Number(2),
		), ""},

		// Mixed type values
		{"object with mixed value types", `{"str": "hello", "num": 42, "bool": true, "null": null}`, value.MustMap(
			value.String("str"), value.String("hello"),
			value.String("num"), value.Number(42),
			value.String("bool"), value.Bool(true),
			value.String("null"), value.Null(),
		), ""},

		// Nested objects
		{"nested object", `{"outer": {"inner": 42}}`, value.MustMap(
			value.String("outer"), value.MustMap(value.String("inner"), value.Number(42)),
		), ""},
		{"deeply nested object", `{"a": {"b": {"c": 1}}}`, value.MustMap(
			value.String("a"), value.MustMap(
				value.String("b"), value.MustMap(value.String("c"), value.Number(1))),
		), ""},

		// Object with array values
		{"object with array", `{"items": [1, 2, 3]}`, value.MustMap(
			value.String("items"), value.NewList(value.Number(1), value.Number(2), value.Number(3)),
		), ""},
		{"object with nested arrays", `{"matrix": [[1, 2], [3, 4]]}`, value.MustMap(
			value.String("matrix"), value.NewList(
				value.NewList(value.Number(1), value.Number(2)),
				value.NewList(value.Number(3), value.Number(4)),
			),
		), ""},

		// Computed keys
		{"uncomputed key from identifier", `{uncomputed: 123}`, value.MustMap(value.String("uncomputed"), value.Number(123)), ""},
		{"computed key with parentheses", `{(keyName): 456}`, value.MustMap(value.String("mykey"), value.Number(456)), ""},
		{"computed key from concatenation", `{('pre' + 'fix'): 789}`, value.MustMap(value.String("prefix"), value.Number(789)), ""},
		{"computed key from property", `{(obj.prop): 'value'}`, value.MustMap(value.String("computed"), value.String("value")), ""},

		// Property access - bracket notation
		{"bracket access with string literal", `{"name": "Bob"}["name"]`, value.String("Bob"), ""},
		{"bracket access with identifier", `{"age": 25}[key]`, value.Number(25), ""},
		{"bracket access computed", `{"x": 10}['x']`, value.Number(10), ""},
		{"nested bracket access", `{"a": {"b": 5}}["a"]["b"]`, value.Number(5), ""},

		// Property access - dot notation
		{"dot access", `{"name": "Charlie"}.name`, value.String("Charlie"), ""},
		{"nested dot access", `{"user": {"name": "Dave"}}.user.name`, value.String("Dave"), ""},
		{"mixed access", `{"users": [{"name": "Eve"}]}.users[0].name`, value.String("Eve"), ""},

		// Object in expressions
		{"object property in arithmetic", `{"x": 10, "y": 20}.x + 5`, value.Number(15), ""},
		{"object property in comparison", `{"score": 85}.score > 80`, value.Bool(true), ""},
		{"object property in concatenation", `'Hello, ' + {"name": "Frank"}.name`, value.String("Hello, Frank"), ""},

		// Object equality (key order irrelevant)
		{"empty objects equal", "{} == {}", value.Bool(true), ""},
		{"same properties equal", `{"a": 1, "b": 2} == {"a": 1, "b": 2}`, value.Bool(true), ""},
		{"different order equal", `{"a": 1, "b": 2} == {"b": 2, "a": 1}`, value.Bool(true), ""},
		{"different values not equal", `{"a": 1} == {"a": 2}`, value.Bool(false), ""},
		{"different keys not equal", `{"a": 1} == {"b": 1}`, value.Bool(false), ""},

		// Error cases
		{"non-string key error", `{123: "value"}`, value.Null(), "must evaluate to string"},
		{"computed non-string key", `{(42): "value"}`, value.Null(), "must evaluate to string"},
		{"missing property", `{"a": 1}.b`, value.Null(), "attribute not found"},
		{"property on null", `{"x": null}.x.y`, value.Null(), "attribute access works for object or array, not null"},
		{"cannot add objects", `{"a": 1} + {"b": 2}`, value.Null(), "object + object unsupported"},
	}

	env := value.MustMap(
		value.String("uncomputed"), value.String("uncomputed"),
		value.String("keyName"), value.String("mykey"),
		value.String("key"), value.String("age"),
		value.String("obj"), value.MustMap(value.String("prop"), value.String("computed")),
	)

	for _, tc := range tests {
		t.Run(tc.Name, tc.test(env))
	}
}
