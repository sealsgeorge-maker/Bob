package moa

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/gitlab-org/moa/ast"
	"gitlab.com/gitlab-org/moa/internal/lexer"
	"gitlab.com/gitlab-org/moa/value"
)

const maxTokens = 10_000

var fuzzEnv = value.MustMap(
	value.String("ctx"), value.MustMap(
		value.String("value"), value.Number(42),
		value.String("str"), value.String("test"),
		value.String("bool"), value.Bool(true),
		value.String("null"), value.Null(),
		value.String("nested"), value.MustMap(
			value.String("deep"), value.MustMap(
				value.String("property"), value.String("found"),
			),
		),
	),
	value.String("foo"), value.MustMap(
		value.String("bar"), value.NewList(
			value.Number(1),
			value.Number(2),
			value.Number(3),
		),
		value.String("baz"), value.String("result"),
		value.String("bob"), value.String("bob"),
	),
	value.String("arr"), value.NewList(
		value.String("first"),
		value.String("second"),
		value.String("third"),
	),
	value.String("obj"), value.MustMap(
		value.String("key"), value.String("value"),
	),
	value.String("nested"), value.MustMap(
		value.String("deep"), value.MustMap(
			value.String("property"), value.String("found"),
		),
	),
	value.String("a"), value.Number(1),
	value.String("b"), value.Number(2),
	value.String("c"), value.Number(3),
	value.String("d"), value.Number(4),
	value.String("x"), value.Number(5),
	value.String("y"), value.Number(6),
	value.String("z"), value.Number(7),
	value.String("name"), value.String("fred"),
	value.String("inputs"), value.MustMap(
		value.String("secret_override"), value.String("s3cret"),
	),
	value.String("output_file"), value.String("/tmp/out"),
	value.String("trueValue"), value.Bool(true),
	value.String("falseValue"), value.Bool(false),
	value.String("min"), value.Func(func(v ...value.Value) (value.Value, error) {
		if len(v) == 0 {
			return value.Null(), nil
		}
		m := v[0]
		for _, val := range v[1:] {
			less, err := val.LessThan(m)
			if err != nil {
				return value.Null(), err
			}
			if less.Truthy() {
				m = val
			}
		}
		return m, nil
	}),
	value.String("max"), value.Func(func(v ...value.Value) (value.Value, error) {
		if len(v) == 0 {
			return value.Null(), nil
		}
		m := v[0]
		for _, val := range v[1:] {
			greater, err := val.GreaterThan(m)
			if err != nil {
				return value.Null(), err
			}
			if greater.Truthy() {
				m = val
			}
		}
		return m, nil
	}),
	value.String("str"), value.Func(func(v ...value.Value) (value.Value, error) {
		if len(v) == 0 {
			return value.String(""), nil
		}
		return value.String(v[0].String()), nil
	}),
)

// FuzzAll tests the scanner, parser, and evaluator robustness across both
// normal and interop (template) modes. Every input is tested against all
// four paths: scanner normal, scanner interop, parse+eval, and
// parse template+eval. Verifies no panics, termination, and deterministic
// evaluation.
func FuzzAll(f *testing.F) {
	// Literals
	f.Add("123")
	f.Add("-123")
	f.Add("+123")
	f.Add("!123")
	f.Add("-456")
	f.Add("3.14")
	f.Add(".5")
	f.Add("12.3.4")
	f.Add("1e2")
	f.Add("1e+2")
	f.Add("1e-2")
	f.Add("1.5e5")
	f.Add("1E-2")
	f.Add("1E-2.5")
	f.Add("1e1e")
	f.Add("123.12e")
	f.Add(`"hello"`)
	f.Add(`'world'`)
	f.Add(`'foobar'`)
	f.Add(`"hel\"lo"`)
	f.Add(`"\uD834\uDD1E"`)
	f.Add(`"f\oo\"bar\n\\"`)
	f.Add(`'f\oo\'bar\n\\'`)
	f.Add("\"hello\nworld\"")
	f.Add("true")
	f.Add("false")
	f.Add("null")
	f.Add("true false null")

	// Arrays
	f.Add("[]")
	f.Add("[1, ]")
	f.Add("[1, 2, 3]")
	f.Add(`["a", "b", "c"]`)
	f.Add("[1, [2, 3], 4]")
	f.Add("[1, 2, 3][0]")
	f.Add("[1, 2, 3][1 + 1]")

	// Objects
	f.Add("{}")
	f.Add(`{foo: "bar"}`)
	f.Add(`{"key": "value"}`)
	f.Add(`{a: 1, b: 2, c: 3}`)
	f.Add(`{nested: {deep: "value"}}`)
	f.Add(`{foo: "bar"}.foo`)
	f.Add(`{"a": "b", }`)
	f.Add(`{a: "b", }`)
	f.Add(`{"a": "b", "b": 1, "array": [1,2], "true": true, "false": false}`)

	// Arithmetic
	f.Add("1 + 1")
	f.Add("10 - 5")
	f.Add("3 * 4")
	f.Add("8 / 2")
	f.Add("11 % 3")
	f.Add("2 + 3 * 4")
	f.Add("(2 + 3) * 4")
	f.Add("1 + 2 - 3 * 4 / 5")
	f.Add("123 - 123")
	f.Add("123 + 123")
	f.Add("123 * 123")
	f.Add("123 / 123")
	f.Add("123 % 123")
	f.Add("a - b * 12.30 / d % 1 + 100")

	// Unary
	f.Add("!!false")
	f.Add("+-123")

	// Comparison
	f.Add("1 == 1")
	f.Add("1 != 2")
	f.Add("1 < 2")
	f.Add("1 <= 2")
	f.Add("2 > 1")
	f.Add("2 >= 1")
	f.Add("123 == 123")
	f.Add("123 != 123")
	f.Add("123 < 123")
	f.Add("123 <= 123")
	f.Add("123 > 123")
	f.Add("123 >= 123")

	// Logical
	f.Add("true && false")
	f.Add("true || false")
	f.Add("123 || 123")
	f.Add("123 && 123")
	f.Add(`a && b || c == c != d || a > b || b < d || x <= x || x >= !y`)

	// String concatenation
	f.Add(`"hello" + " world"`)
	f.Add(`"a" + "b" + "c"`)
	f.Add(`'foo' + 'bar'`)

	// Identifiers and access
	f.Add("foo")
	f.Add("foo_bar")
	f.Add("_private")
	f.Add("foo.bar")
	f.Add("foo.bar.baz")
	f.Add("foo.bar.baa")
	f.Add("foo.bar.baa()")
	f.Add("foo.bar.baa(1)")
	f.Add("foo.bar.baa[0]")
	f.Add("foo.bar.baa[0](1)")
	f.Add("arr[0]")
	f.Add(`obj["key"]`)
	f.Add("foo.bar[0].baz")
	f.Add("foo. bar.buzz")
	f.Add("inputs.e_not_a_num")

	// Function calls
	f.Add("min(1, 2, 3)")
	f.Add("max(10, 20)")
	f.Add("str(123)")
	f.Add("foo.bar()")

	// Parentheses
	f.Add("(1 + 2)")
	f.Add("((1 + 2) * 3)")
	f.Add(`("foo")`)

	// Complex expressions
	f.Add("(1 + 2) * 3 - 4 / 2")
	f.Add(`({'hello': [1 + 10]}).hello`)
	f.Add(`({'hello': [1 + 10]})['hello']`)
	f.Add(`[{a: 1}, {a: 2}][0].a`)

	// Templates in strings
	f.Add(`"${{}}"`)
	f.Add(`"${{ 'foobar' }}"`)
	f.Add(`"x${{ 'foobar' }}y"`)
	f.Add(`"hello \${{ \"world\" }}"`)
	f.Add(`"${{ 1 }}${{ 1 }}"`)
	f.Add(`"${{ 1 }} ${{ 1 }}"`)
	f.Add(`"${{ 1 }}""${{ 1 }}"`)
	f.Add(`"${ string"`)
	f.Add(`"${{ ident }"`)
	f.Add(`"hello ${{ 'world' }}"`)
	f.Add(`"\${{ 'world' }}"`)
	f.Add(`"hello ${{ "wo ${{ {'foo': {'foo': 'bar'}} }}rld" }}"`)
	f.Add(`"hello ${{ 'wo ${{ {} }}rld' }}"`)
	f.Add(`"${{ "invalid \e" }}"`)

	// Interop templates
	f.Add("hello world")
	f.Add("simple text")
	f.Add(`"hello ${{ 1 }}"`)
	f.Add(`text with ${{ 1 + 2 }} expression`)
	f.Add(`${{ "only expression" }}`)
	f.Add(`prefix ${{ "mid" }} suffix`)
	f.Add(`${{ "a" }} ${{ "b" }} ${{ "c" }}`)
	f.Add(`with variable ${{ ctx.value }}`)
	f.Add(`math ${{ 10 * 5 + 3 }} result`)
	f.Add(`complex ${{ ctx.nested.deep.property }} access`)
	f.Add(`a ${{ b }} c`)
	f.Add(`a ${{ "b" }} c`)
	f.Add(`${{ trueValue }}${{ falseValue }}`)
	f.Add(`${{ "1" }} b ${{ "2" }}`)
	f.Add(`foo ${{ "hello ${{ "world" }}" }}`)
	f.Add(`hello ${{ '${{ "world" }}' }}`)
	f.Add(`${{a}} b ${{ c["${{"d"}}"] }} e ${{f}}`)
	f.Add(`hi${{ { a: { b: 'c' }} }}`)
	f.Add(`hello \${{ "world" }}`)
	f.Add(`\${{ 1 + 2 }}`)
	f.Add(`\${{"a"}}${{"b"}}\${{"d"}}`)
	f.Add(`<${{ "\${{'a'}}${{"b"}}\${{'d'}}" }}>`)
	f.Add(`${{ "${{'a'}} b ${{'c'}}" }}`)
	f.Add(`foo ${{ "h ${{ "i" }}" }}`)
	f.Add(`${{ 'hi ${{ ident }} there' }}`)
	f.Add(`${{'hello world'}}`)
	f.Add(`echo \"{\\"value\\":\\"${{ "b" }}\\"}"`)
	f.Add(`SECRET=${{ inputs.secret_override }}; echo \"{\\"name\\":\\"secret\\",\\"value\\":\\"${SECRET}\\"}" >${{ output_file }}`)

	// Escaped
	f.Add(`\$`)
	f.Add(`\${{ 1 + 2 }}`)

	// Partial expression tags
	f.Add("$")
	f.Add("${")
	f.Add("${{")
	f.Add("}}")
	f.Add("$ hello")
	f.Add("hello $")
	f.Add("hello ${")
	f.Add(`${{ "a" }}$`)
	f.Add(`${{ "a" }}${`)
	f.Add(`${{ }}`)

	// Operators and punctuation
	f.Add("==")
	f.Add("!=")
	f.Add("&&")
	f.Add("||")
	f.Add("<=")
	f.Add(">=")
	f.Add("(){}[].:,|")
	f.Add("( z ) * (( x.y )) + a[1] + {a: b, b: 'yes'}")
	f.Add("a &! b")

	// Reserved words
	f.Add("var")
	f.Add("if")
	f.Add("for")
	f.Add("return")
	f.Add("func")

	// Braces
	f.Add("{{}}")
	f.Add("{{{}}}")
	f.Add("}}}")
	f.Add("{{{")

	// Edge cases and invalid inputs
	f.Add("")
	f.Add(" ")
	f.Add("\t\n\r")
	f.Add(".")
	f.Add("..")
	f.Add("...")
	f.Add("=")
	f.Add("&")
	f.Add("()")
	f.Add("[][]")
	f.Add("{}{}")
	f.Add("1 + ")
	f.Add("+ 1")
	f.Add("1 1")
	f.Add(". foo")
	f.Add("foo .")
	f.Add("?")
	f.Add("foo.bar?")
	f.Add("foo.>")
	f.Add("( 1 ]")
	f.Add(`${{ "foo" }}`)
	f.Add(`( z ) * \ x`)
	f.Add("1foo")
	f.Add("๗var")
	f.Add(`'invalid single quote str\ping'`)
	f.Add(`"invalid doub;e quote \z string"`)
	f.Add(`"template with outside invalid str\ping ${{ 'hi' }}"`)
	f.Add(`"The interrupting sheep wh-`)

	// Benchmark input
	f.Add(`( a ) * (( b )) / ( "foo" ) * foo.bar - "hello \"world\"" 'foo\\\'bar' + "${{ 0.5 }}" % d`)

	f.Fuzz(func(t *testing.T, input string) {
		candidates := []string{
			// Raw
			input,

			// Binary operators
			"a + " + input,
			input + " + a",
			input + " - 1",
			input + " * 2",
			input + " / 2",
			input + " % 2",
			input + " == 1",
			input + " != 1",
			input + " < 1",
			input + " <= 1",
			input + " > 1",
			input + " >= 1",
			input + " && true",
			input + " || false",

			// Unary operators
			"!" + input,
			"-" + input,
			"+" + input,

			// Grouping
			"(" + input + ")",
			"[" + input + "]",
			"{key: " + input + "}",

			// Access
			"foo." + input,
			input + ".bar",
			input + "[0]",
			input + `["key"]`,

			// Function calls
			"str(" + input + ")",
			"min(" + input + ", 1)",
			"max(1, " + input + ")",

			// Templates
			`${{ ` + input + ` }}`,
			`hello ${{ ` + input + ` }} world`,
			`"hello ` + input + `"`,
			`"${{ ` + input + ` }}"`,
		}

		for _, candidate := range candidates {
			assertScanTerminates(t, lexer.NewScanner(strings.NewReader(candidate)))
			assertScanTerminates(t, lexer.NewScanner(strings.NewReader(candidate), lexer.WithInteroperabilityMode()))

			if expr, err := Parse(candidate); err == nil {
				assertDeterministic(t, expr)
			}
			if expr, err := ParseTemplate(candidate); err == nil {
				assertDeterministic(t, expr)
			}
		}
	})
}

func assertScanTerminates(t *testing.T, s *lexer.Scanner) {
	t.Helper()

	for i := 0; i < maxTokens; i++ {
		tok := s.Scan()
		if tok.Type == lexer.EOF {
			return
		}
	}

	t.Fatalf("scanner did not reach EOF within %d tokens", maxTokens)
}

func assertDeterministic(t *testing.T, expr ast.Expr) {
	t.Helper()

	result, evalErr := Evaluate(expr, fuzzEnv)
	result2, evalErr2 := Evaluate(expr, fuzzEnv)

	require.Equal(t, evalErr, evalErr2)

	if evalErr == nil {
		resultString := result.String()
		resultKind := result.Kind()
		resultTruthy := result.Truthy()

		require.NoError(t, evalErr2, "non-deterministic evaluation: first succeeded, second failed")
		assert.Equal(t, resultString, result2.String(), "non-deterministic evaluation")
		assert.Equal(t, resultKind, result2.Kind(), "non-deterministic kind")
		assert.Equal(t, resultTruthy, result2.Truthy(), "non-deterministic truthy")
	}
}
