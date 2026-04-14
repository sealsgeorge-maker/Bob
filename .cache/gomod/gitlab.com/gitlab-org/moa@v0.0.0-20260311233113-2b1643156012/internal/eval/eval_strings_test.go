package eval

import (
	"testing"

	"gitlab.com/gitlab-org/moa/stdlib"
	"gitlab.com/gitlab-org/moa/value"
)

func TestEval_Strings(t *testing.T) {
	tests := []testCase{
		// String concatenation
		{"simple concatenation", `'hello' + ' world'`, value.String("hello world"), ""},
		{"multiple concatenation", `'a' + 'b' + 'c'`, value.String("abc"), ""},
		{"concatenate with empty string", `'hello' + ''`, value.String("hello"), ""},
		{"empty strings concatenation", `'' + ''`, value.String(""), ""},

		// Mixed quote styles
		{"single and double quote concat", `'hello' + " world"`, value.String("hello world"), ""},
		{"double and single quote concat", `"hello" + ' world'`, value.String("hello world"), ""},

		// Single-quoted strings (raw)
		{"single quoted with backslash", `'path\\to\\file'`, value.String("path\\to\\file"), ""},
		{"single quoted with escaped quote", `'it\'s nice'`, value.String("it's nice"), ""},
		{"single quoted with escaped backslash", `'back\\slash'`, value.String("back\\slash"), ""},

		// Double-quoted strings (with escapes)
		{"double quoted newline", `"line1\nline2"`, value.String("line1\nline2"), ""},
		{"double quoted tab", `"col1\tcol2"`, value.String("col1\tcol2"), ""},
		{"double quoted carriage return", `"line1\rline2"`, value.String("line1\rline2"), ""},
		{"double quoted backslash", `"path\\to\\file"`, value.String("path\\to\\file"), ""},
		{"double quoted forward slash", `"https:\/\/example.com"`, value.String("https://example.com"), ""},
		{"double quoted quote", `"she said \"hi\""`, value.String("she said \"hi\""), ""},
		{"double quoted alert", `"\a"`, value.String("\a"), ""},
		{"double quoted backspace", `"\b"`, value.String("\b"), ""},
		{"double quoted form feed", `"\f"`, value.String("\f"), ""},
		{"double quoted vertical tab", `"\v"`, value.String("\v"), ""},
		{"double quoted escaped template", `"\${{ 'hi' }}"`, value.String("${{ 'hi' }}"), ""},
		{"multiple escape sequences", `"a\nb\tc\rd"`, value.String("a\nb\tc\rd"), ""},

		// Unicode
		{"unicode in single quotes", `'hello 世界'`, value.String("hello 世界"), ""},
		{"unicode in double quotes", `"hello 世界"`, value.String("hello 世界"), ""},
		{"emoji in string", `'hello 👋'`, value.String("hello 👋"), ""},
		{"mixed unicode", `'café ☕'`, value.String("café ☕"), ""},

		// String comparisons
		{"lexicographic less than", `'abc' < 'def'`, value.Bool(true), ""},
		{"lexicographic greater than", `'xyz' > 'abc'`, value.Bool(true), ""},
		{"string equality", `'test' == 'test'`, value.Bool(true), ""},
		{"string inequality", `'test' != 'TEST'`, value.Bool(true), ""},
		{"empty string comparison", `'' < 'a'`, value.Bool(true), ""},

		// Templates in complex expressions
		{"template in comparison", `"${{ name }}" == 'world'`, value.Bool(true), ""},
		{"template in concatenation chain", `"${{ one }}" + "-" + "${{ two }}"`, value.String("1-2"), ""},

		// Single-quoted strings don't process templates
		{"single quoted preserves template syntax", `'${{ name }}'`, value.String("${{ name }}"), ""},
		{"single quoted with escaped template syntax", `'\\${{ test }}'`, value.String("\\${{ test }}"), ""},
	}

	env := value.MustMap(
		value.String("one"), value.String("1"),
		value.String("two"), value.String("2"),
		value.String("name"), value.String("world"))

	for _, tc := range tests {
		t.Run(tc.Name, tc.test(env))
	}
}

func TestEval_Templates(t *testing.T) {
	tests := []testCase{
		{"$ hello", `$ hello`, value.String("$ hello"), ""},
		{"$", `$`, value.String("$"), ""},

		// Basic template interpolation
		{"simple variable interpolation", `hello ${{ name }}`, value.String("hello fred"), ""},
		{"template at start", `${{ name }} is here`, value.String("fred is here"), ""},
		{"template at end", `hello ${{ name }}`, value.String("hello fred"), ""},
		{"multiple templates", `${{ greeting }}, ${{ name }}!`, value.String("hello, fred!"), ""},
		{"includes quotes", `"""" Hi, ${{ "sally" }}! """`, value.String(`"""" Hi, sally! """`), ""},

		// Templates with expressions
		{"template with property access", `user is ${{ user.name }}`, value.String("user is Alice"), ""},
		{"template with concatenation", `result: ${{ 'foo' + 'bar' }}`, value.String("result: foobar"), ""},
		{"template with nested property", `city: ${{ user.address.city }}`, value.String("city: NYC"), ""},
		{"template with array access", `first: ${{ items[0] }}`, value.String("first: apple"), ""},

		// Complex templates
		{"template in concatenation", `${{ 'prefix' + "${{ name }}" + 'suffix' }}`, value.String("prefixfredsuffix"), ""},
		{"multiple expressions with text", `${{ a }}+${{ b }}=${{ c }}`, value.String("a+b=c"), ""},
		{"template with object property", `${{ obj['key'] }}`, value.String("value"), ""},

		// Escaped template syntax
		{"escaped template in double quotes", `"\${{ 'test' }}"`, value.String(`"${{ 'test' }}"`), ""},

		// Automatic coercion in templates (from spec)
		{"template with null", `value: ${{ nullValue }}`, value.String("value: <null>"), ""},
		{"template with true", `value: ${{ trueValue }}`, value.String("value: true"), ""},
		{"template with false", `value: ${{ falseValue }}`, value.String("value: false"), ""},
		{"template with integer", `value: ${{ intVal }}`, value.String("value: 9900"), ""},
		{"template with float", `value: ${{ pi }}`, value.String("value: 3.14"), ""},
		{"template with array", `value: ${{ arr }}`, value.String("value: [1, 2, 3]"), ""},
		{"template with object", `value: ${{ obj }}`, value.String(`value: {"key": "value"}`), ""},

		// Nested templates
		{"template evaluating to string with text", `outer ${{ inner }}`, value.String("outer nested text"), ""},

		// Empty templates
		{"empty template", `${{}}`, value.String(""), ""},
		{"template with whitespace", `${{ }}`, value.String(""), ""},

		// Nesting and escaping combinations
		{"nested with escaping", `${{a}} b ${{ c[zero] }} e ${{f}} \${{({a: \"hi ${{3*5}}\"})}}`, value.String(`a b c e f ${{({a: \"hi 15\"})}}`), ""},

		// Template inception - templates generating template syntax
		{"template generating templates", `${{ 'prefix ${{' + name + '}} suffix' }}`, value.String("prefix ${{fred}} suffix"), ""},
		{"escaped template in template", `${{ 'start \\${{' + greeting + '}} end' }}`, value.String("start \\${{hello}} end"), ""},

		// Deeply nested object/array access with templates
		{"template with nested property access", `${{ user.address.city }}`, value.String("NYC"), ""},
		{"array index from template", `${{ items[zero + 1] }}`, value.String("banana"), ""},
		{"template in template in object", `${{ deepObj["${{ 'a' + a }}"]["${{ 'b' + b }}"] }}`, value.String("bb"), ""},

		// Mathematical madness with templates
		{"template math inception", `incept: ${{ num("${{ pi * 2 }}") + num("${{ zero + num('6') }}") }}`, value.String("incept: 12.28"), ""},
		{"template with calculated property", `prop: ${{ user["${{ 'na' + 'me' }}"] + ' lives in ' + user["${{ 'add' + 'ress' }}"]["${{ 'ci' + 'ty' }}"] }}`, value.String("prop: Alice lives in NYC"), ""},

		// String manipulation chaos
		{"template string with nested escapes", `${{ 'He said "I have \\${{ money }}" but really ${{ greeting }}' }}`, value.String(`He said "I have \${{ money }}" but really ${{ greeting }}`), ""},
		{"template with quote madness", `${{ '"' + greeting + ' "' + name + '" said "' + user.name + '"' }}`, value.String("\"hello \"fred\" said \"Alice\""), ""},

		// Conditional template hell
		{"nested ternary with templates", `${{ pi > 1 && 'big: ${{ name }}' && "small: ${{ greeting }}" }}`, value.String("small: hello"), ""},
		{"template in condition", `${{ "${{ pi }}" || 'long number' || 'short' }}`, value.String("3.14"), ""},

		// Array/object construction madness
		{"template creating complex object", `obj: ${{ {name: "${{ greeting }} ${{ name }}", data: ["${{ a }}", "${{ b }}", "${{ c }}"]} }}`, value.String(`obj: {"name": "hello fred", "data": ["a", "b", "c"]}`), ""},
		{"template with dynamic array", `array: ${{ ["${{ greeting }}", "${{ name }}", "${{ user.name }}"] }}`, value.String(`array: ["hello", "fred", "Alice"]`), ""},

		// Function call simulation with templates
		{"template simulating function calls", `${{ 'len(' + name + ') == len(' + name + ')' }}`, value.String("len(fred) == len(fred)"), ""},

		// Recursive-like template structures
		{"template referencing template syntax", `${{ 'Template: ${{' }}${{ name }}}} evaluates to: ${{ name }}`, value.String("Template: ${{fred}} evaluates to: fred"), ""},
		{"template building template", `${{name}}'s surname is "\${{surname["${{name}}"]}}"`, value.String(`fred's surname is "${{surname["fred"]}}"`), ""},

		// Unicode and special character chaos
		{"template with unicode in keys", `${{ unicodeObj["${{ unicodeKey }}"] }}`, value.String("unicode value"), ""},
		{"template with emoji math", `${{ emojiStr + ' + ' + name + ' = 🌍' }}`, value.String("🚀 rocket + fred = 🌍"), ""},

		// Whitespace and formatting madness
		{"template with crazy whitespace", `${{   'start'   +   " ${{    name    }} "   +   'end'   }}`, value.String("start fred end"), ""},
		{"template with newlines", `line1\n${{ greeting }}\nline3'`, value.String(`line1\nhello\nline3'`), ""},

		// Type coercion insanity
		{"template with mixed type operations", `${{ trueValue }}${{ falseValue }}\${{ pi }}${{ pi }}`, value.String(`truefalse${{ pi }}3.14`), ""},
		{"template coercion chain", `${{ (str(pi)) + str(trueValue) + str(arr) }}`, value.String("3.14true[1, 2, 3]"), ""},

		// Performance stress tests
		{"template with massive nesting", `${{ 'a' + "${{ 'b' + "${{ 'c' + "${{ 'd' + "${{ 'e' + name }}" }}" }}" }}" }}`, value.String("abcdefred"), ""},
		{"template with many interpolations", `${{ a + b + c + "${{ "foo" }}" + "${{ greeting }}" + "${{ name }}" }}`, value.String("abcfoohellofred"), ""},
	}

	env := stdlib.NewEnv()
	env.RegisterFunction(stdlib.Functions()...)
	env.AddContext("a", value.String("a"))
	env.AddContext("b", value.String("b"))
	env.AddContext("c", value.String("c"))
	env.AddContext("f", value.String("f"))
	env.AddContext("name", value.String("fred"))
	env.AddContext("greeting", value.String("hello"))
	env.AddContext("zero", value.Number(0))
	env.AddContext("nullValue", value.Null())
	env.AddContext("trueValue", value.Bool(true))
	env.AddContext("falseValue", value.Bool(false))
	env.AddContext("intVal", value.Number(9900))
	env.AddContext("pi", value.Number(3.14))
	env.AddContext("arr", value.NewList(value.Number(1), value.Number(2), value.Number(3)))
	env.AddContext("obj", value.MustMap(value.String("key"), value.String("value")))
	env.AddContext("inner", value.String("nested text"))
	env.AddContext("items", value.NewList(value.String("apple"), value.String("banana")))
	env.AddContext("user", value.MustMap(
		value.String("name"), value.String("Alice"),
		value.String("address"), value.MustMap(value.String("city"), value.String("NYC"))))
	env.AddContext("deepObj", value.MustMap(
		value.String("aa"), value.MustMap(value.String("bb"), value.String("bb"))))
	env.AddContext("unicodeObj", value.MustMap(value.String("🔑"), value.String("unicode value")))
	env.AddContext("unicodeKey", value.String("🔑"))
	env.AddContext("emojiStr", value.String("🚀 rocket"))

	for _, tc := range tests {
		t.Run(tc.Name, tc.test(env.Value(), templateMode()))
	}
}
