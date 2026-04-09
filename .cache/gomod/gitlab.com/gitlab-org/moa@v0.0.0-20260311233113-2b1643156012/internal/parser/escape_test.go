package parser

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/moa/ast"
	"gitlab.com/gitlab-org/moa/value"
)

func TestEscapeTemplate(t *testing.T) {
	t.Run("direct", func(t *testing.T) {
		tests := []struct {
			name     string
			input    string
			expected string
		}{
			{
				name:     "no expressions",
				input:    "hello world",
				expected: "hello world",
			},
			{
				name:     "single expression",
				input:    `hello ${{ "world" }}`,
				expected: `hello \${{ "world" }}`,
			},
			{
				name:     "multiple expressions",
				input:    `${{ a }} and ${{ b }}`,
				expected: `\${{ a }} and \${{ b }}`,
			},
			{
				name:     "consecutive expressions",
				input:    `${{ a }}${{ b }}`,
				expected: `\${{ a }}\${{ b }}`,
			},
			{
				name:     "empty string",
				input:    "",
				expected: "",
			},
			{
				name:     "only dollar",
				input:    "$",
				expected: "$",
			},
			{
				name:     "only single template",
				input:    "${{ a }}",
				expected: `\${{ a }}`,
			},

			{
				name:     "dollar without braces",
				input:    "price is $100",
				expected: "price is $100",
			},
			{
				name:     "partial opener",
				input:    "foo ${ bar",
				expected: "foo ${ bar",
			},
			{
				name:     "backslash not before expression unchanged",
				input:    `echo \"hello\"`,
				expected: `echo \"hello\"`,
			},
			{
				name:     "double backslash not before expression unchanged",
				input:    `echo \\"hello\\"`,
				expected: `echo \\"hello\\"`,
			},
			{
				name:     "shell escapes unchanged",
				input:    `echo \"{\\\"name\\\":\\\"value\\\"}\"`,
				expected: `echo \"{\\\"name\\\":\\\"value\\\"}\"`,
			},
			{
				name:     "backslash before expression doubled",
				input:    `hello \${{ a }}`,
				expected: `hello \\\${{ a }}`,
			},
			{
				name:     "double backslash before expression",
				input:    `hello \\${{ a }}`,
				expected: `hello \\\\\${{ a }}`,
			},
			{
				name:     "triple backslash before expression",
				input:    `hello \\\${{ a }}`,
				expected: `hello \\\\\\\${{ a }}`,
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				assert.Equal(t, tc.expected, EscapeTemplate(tc.input))
			})
		}
	})

	t.Run("round-trip", func(t *testing.T) {
		tests := []struct {
			name  string
			input string
		}{
			{
				name:  "plain text",
				input: "hello world",
			},
			{
				name:  "text with expression syntax",
				input: `hello ${{ "world" }}`,
			},
			{
				name:  "multiple expressions",
				input: `${{ a }} and ${{ b }}`,
			},
			{
				name:  "expression with operators",
				input: `result: ${{ 1 + 2 }}`,
			},
			{
				name:  "complex shell-like input",
				input: `SECRET=${{ inputs.secret }}; echo "${{ output }}"`,
			},
			{
				name:  "empty string",
				input: "",
			},
			{
				name:  "only expression",
				input: `${{ foo }}`,
			},
			{
				name:  "expression with special chars",
				input: `path/${{ name }}/file.txt`,
			},
			{
				name:  "backslashes not near expressions preserved",
				input: `echo \"hello\"`,
			},
			{
				name:  "double backslashes not near expressions preserved",
				input: `echo \\"hello\\"`,
			},
			{
				name:  "shell escapes preserved",
				input: `echo \"{\\\"name\\\":\\\"value\\\"}\"`,
			},
			{
				name:  "escaped expression in input",
				input: `hello \${{ "world" }}`,
			},
			{
				name:  "double backslash before expression",
				input: `hello \\${{ "world" }}`,
			},
			{
				name:  "triple backslash before expression",
				input: `hello \\\${{ "world" }}`,
			},
			{
				name:  "backslash at end of string",
				input: `hello\`,
			},
			{
				name:  "backslash before dollar no braces",
				input: `cost is \$100`,
			},
			{
				name:  "mixed backslash contexts",
				input: `echo \"${{ name }}\" and \${{ literal }}`,
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				escaped := EscapeTemplate(tc.input)

				expr, err := New(escaped, WithInteroperabilityMode()).Parse()
				require.NoError(t, err, "parsing escaped input should not error")

				lit, ok := expr.(*ast.Literal)
				require.True(t, ok, "escaped input should parse as a Literal, got %T", expr)

				assert.Equal(t, tc.input, lit.Value.String(),
					"round-trip should preserve the original input")
			})
		}
	})
}

func TestParseTemplateLiteralBackslashDepth(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		// odd n - lexer valid
		{name: "odd 1", input: `\${{`, expected: `${{`},
		{name: "odd 3", input: `\\\${{`, expected: `\${{`},
		{name: "odd 5", input: `\\\\\${{`, expected: `\\${{`},

		// even n - the lexer never produces these (it opens an expression
		// instead), but documenting the behaviour for completeness.
		// (n-1)/2 truncates, so even n behaves the same as n-1.
		{name: "even 0", input: `${{`, expected: `${{`},
		{name: "even 2", input: `\\${{`, expected: `${{`},
		{name: "even 4", input: `\\\\${{`, expected: `\${{`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, value.String(tc.expected), parseTemplateLiteral(tc.input))
		})
	}
}
