package eval

import (
	"testing"

	"gitlab.com/gitlab-org/moa/value"
)

func TestEval_Identifiers(t *testing.T) {
	tests := []testCase{
		// Simple identifier resolution
		{"simple identifier", "foo", value.Number(42), ""},
		{"identifier with underscore", "my_var", value.String("hello"), ""},
		{"identifier starting with underscore", "_private", value.Bool(true), ""},
		{"identifier with number", "var1", value.Number(100), ""},
		{"identifier with multiple numbers", "var123", value.Number(200), ""},

		// Case sensitivity
		{"lowercase identifier", "name", value.String("alice"), ""},
		{"uppercase identifier", "NAME", value.String("ALICE"), ""},
		{"mixed case identifier", "Name", value.String("Alice"), ""},
		{"case distinguishes identifiers", "foo", value.Number(42), ""},

		// Unicode identifiers
		{"unicode identifier", "café", value.String("coffee"), ""},
		{"unicode identifier with emoji context", "変数", value.Number(123), ""},

		// Nested property access (dot notation)
		{"property access", "user.name", value.String("Bob"), ""},
		{"nested property access", "user.address.city", value.String("NYC"), ""},
		{"deeply nested property", "config.database.connection.host", value.String("localhost"), ""},

		// Identifier in expressions
		{"identifier in arithmetic", "num + 10", value.Number(60), ""},
		{"identifier in comparison", "num > 40", value.Bool(true), ""},
		{"multiple identifiers", "foo + num", value.Number(92), ""},

		// Error cases - missing identifiers
		{"unknown identifier", "unknown", value.Null(), "attribute not found"},
		{"unknown property", "user.unknown", value.Null(), "attribute not found"},
		{"unknown nested property", "user.address.unknown", value.Null(), "attribute not found"},
		{"property on null", "nullValue.property", value.Null(), "attribute access works for object or array, not null"},
		{"property on number", "num.property", value.Null(), "attribute access works for object or array, not number"},
		{"property on string", "name.property", value.Null(), "invalid key: string requires number key not string"},
		{"property on boolean", "_private.property", value.Null(), "attribute access works for object or array, not bool"},
	}

	env := value.MustMap(
		value.String("foo"), value.Number(42),
		value.String("my_var"), value.String("hello"),
		value.String("_private"), value.Bool(true),
		value.String("var1"), value.Number(100),
		value.String("var123"), value.Number(200),
		value.String("name"), value.String("alice"),
		value.String("NAME"), value.String("ALICE"),
		value.String("Name"), value.String("Alice"),
		value.String("café"), value.String("coffee"),
		value.String("変数"), value.Number(123),
		value.String("num"), value.Number(50),
		value.String("nullValue"), value.Null(),
		value.String("user"), value.MustMap(
			value.String("name"), value.String("Bob"),
			value.String("address"), value.MustMap(
				value.String("city"), value.String("NYC"),
				value.String("zip"), value.String("10001"),
			),
		),
		value.String("config"), value.MustMap(
			value.String("database"), value.MustMap(
				value.String("connection"), value.MustMap(
					value.String("host"), value.String("localhost"),
					value.String("port"), value.Number(5432),
				),
			),
		),
	)

	for _, tc := range tests {
		t.Run(tc.Name, tc.test(env))
	}
}
