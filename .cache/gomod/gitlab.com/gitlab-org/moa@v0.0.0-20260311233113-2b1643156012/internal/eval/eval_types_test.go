package eval

import (
	"testing"

	"gitlab.com/gitlab-org/moa/value"
)

func TestEval_TypeOperations(t *testing.T) {
	tests := []testCase{
		// Valid string operations
		{"string add string", "'hello' + ' world'", value.String("hello world"), ""},
		{"empty string add string", "'' + 'test'", value.String("test"), ""},
		{"string add empty string", "'test' + ''", value.String("test"), ""},

		// Valid logical operations (any type)
		{"logical not number", "!0", value.Bool(true), ""},
		{"logical not string", "!'hello'", value.Bool(false), ""},
		{"logical not null", "!null", value.Bool(true), ""},
		{"logical not array", "![]", value.Bool(true), ""},
		{"logical not object", "!{}", value.Bool(true), ""},
		{"logical and mixed types", "5 && 'hello'", value.String("hello"), ""},
		{"logical or mixed types", "0 || 'default'", value.String("default"), ""},

		// Valid comparison operations
		{"number compare number", "5 < 10", value.Bool(true), ""},
		{"string compare string", "'abc' < 'def'", value.Bool(true), ""},
		{"boolean compare boolean", "false < true", value.Bool(true), ""},
		{"equality any types", "5 == '5'", value.Bool(false), ""},
		{"inequality any types", "null != 0", value.Bool(true), ""},

		// Invalid arithmetic on non-numbers
		{"string add number", "'hello' + 5", value.Null(), "string + number unsupported"},
		{"number add string", "5 + 'hello'", value.Null(), "number + string unsupported"},
		{"string sub string", "'hello' - 'world'", value.Null(), "string - string unsupported"},
		{"string mult string", "'hello' * 'world'", value.Null(), "string * string unsupported"},
		{"string div string", "'hello' / 'world'", value.Null(), "string / string unsupported"},
		{"string mod string", "'hello' % 'world'", value.Null(), "string % string unsupported"},
		{"boolean add boolean", "true + false", value.Null(), "bool + bool unsupported"},
		{"null add null", "null + null", value.Null(), "null + null unsupported"},
		{"array add array", "[1, 2] + [3, 4]", value.Null(), "array + array unsupported"},
		{"object add object", `{"a": 1} + {"b": 2}`, value.Null(), "object + object unsupported"},

		// Invalid unary operations on non-numbers
		{"unary plus string", "+'hello'", value.Null(), "unary + only supported on numbers"},
		{"unary minus string", "-'hello'", value.Null(), "invalid kind"},
		{"unary plus boolean", "+true", value.Null(), "unary + only supported on numbers"},
		{"unary minus null", "-null", value.Null(), "invalid kind"},
		{"unary plus array", "+[]", value.Null(), "unary + only supported on numbers"},
		{"unary minus array", "-[]", value.Null(), "invalid kind"},
		{"unary minus object", "-{}", value.Null(), "invalid kind"},
		{"unary plus object", "+{}", value.Null(), "invalid kind"},

		// Mixed invalid operations
		{"number sub string", "10 - 'five'", value.Null(), "number - string unsupported"},
		{"boolean mult number", "true * 5", value.Null(), "bool * number unsupported"},
		{"null div number", "null / 2", value.Null(), "null / number unsupported"},
		{"array mod number", "[1, 2] % 3", value.Null(), "array % number unsupported"},
		{"object sub number", `{"a": 1} - 5`, value.Null(), "object - number unsupported"},

		// No implicit type conversion
		{"no string to number conversion", "'5' + 3", value.Null(), "string + number unsupported"},
		{"no boolean to number conversion", "true + 1", value.Null(), "bool + number unsupported"},
		{"no array to string conversion", "[1, 2] + 'test'", value.Null(), "array + string unsupported"},
	}

	for _, tc := range tests {
		t.Run(tc.Name, tc.test(value.MustMap()))
	}
}
