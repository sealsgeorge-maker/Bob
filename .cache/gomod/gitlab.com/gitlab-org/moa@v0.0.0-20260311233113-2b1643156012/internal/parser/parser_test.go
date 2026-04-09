package parser

import (
	"fmt"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/moa/ast"
	"gitlab.com/gitlab-org/moa/internal/lexer"
	"gitlab.com/gitlab-org/moa/value"
)

func TestParserValid(t *testing.T) {
	tests := []struct {
		input    string
		expected ast.Expr
		options  []Option
	}{
		{
			input: "123",
			expected: &ast.Literal{
				Position: ast.Position{Len: 3},
				Value:    value.Number(123),
			},
		},
		{
			input: "-123",
			expected: &ast.Unary{
				Position: ast.Position{Len: 1},
				Op:       ast.Subtract,
				RHS: &ast.Literal{
					Position: ast.Position{Off: 1, Len: 3},
					Value:    value.Number(123),
				},
			},
		},
		{
			input: "+123",
			expected: &ast.Unary{
				Position: ast.Position{Len: 1},
				Op:       ast.Add,
				RHS: &ast.Literal{
					Position: ast.Position{Off: 1, Len: 3},
					Value:    value.Number(123),
				},
			},
		},
		{
			input: "!123",
			expected: &ast.Unary{
				Position: ast.Position{Len: 1},
				Op:       ast.Not,
				RHS: &ast.Literal{
					Position: ast.Position{Off: 1, Len: 3},
					Value:    value.Number(123),
				},
			},
		},
		{
			input: "null",
			expected: &ast.Literal{
				Position: ast.Position{Off: 0, Len: 4},
				Value:    value.Null(),
			},
		},
		{
			input: `"hel\"lo"`,
			expected: &ast.Literal{
				Position: ast.Position{Len: 9},
				Value:    value.String("hel\"lo"),
			},
		},
		{
			input: `'foobar'`,
			expected: &ast.Literal{
				Position: ast.Position{Len: 8},
				Value:    value.String("foobar"),
			},
		},
		{
			input: `"${{}}"`,
			expected: &ast.Template{
				Position: ast.Position{Off: 0, Len: 7},
			},
		},
		{
			input: `  "${{   }}"`,
			expected: &ast.Template{
				Position: ast.Position{Off: 2, Len: 10},
			},
		},
		{
			input: `"${{ 'foobar' }}"`,
			expected: &ast.Template{
				Position: ast.Position{Len: 17},
				Exprs: []ast.Expr{
					&ast.Literal{
						Position: ast.Position{Off: 5, Len: 8},
						Value:    value.String("foobar"),
					},
				},
			},
		},
		{
			input: `"x${{ 'foobar' }}y"`,
			expected: &ast.Template{
				Position: ast.Position{Len: 19},
				Exprs: []ast.Expr{
					&ast.Literal{
						Position: ast.Position{Len: 2},
						Value:    value.String("x"),
					},
					&ast.Literal{
						Position: ast.Position{Off: 6, Len: 8},
						Value:    value.String("foobar"),
					},
					&ast.Literal{
						Position: ast.Position{Off: 17, Len: 2},
						Value:    value.String("y"),
					},
				},
			},
		},
		{
			input: `("foo")`,
			expected: &ast.Parentheses{
				Position: ast.Position{Len: 7},
				Expr: &ast.Literal{
					Position: ast.Position{Off: 1, Len: 5},
					Value:    value.String("foo")},
			},
		},
		{
			input: `foo`,
			expected: &ast.Ident{
				Position: ast.Position{Off: 0, Len: 3},
				Name:     "foo",
			},
		},
		{
			input: `foo.bar`,
			expected: &ast.Selector{
				Position: ast.Position{Off: 3, Len: 4},
				From: &ast.Ident{
					Position: ast.Position{Off: 0, Len: 3},
					Name:     "foo",
				},
				Select: &ast.Literal{
					Position: ast.Position{Off: 4, Len: 3},
					Value:    value.String("bar"),
				},
			},
		},
		{
			input: `foo.bar.baa`,
			expected: &ast.Selector{
				Position: ast.Position{Off: 7, Len: 4},
				From: &ast.Selector{
					Position: ast.Position{Off: 3, Len: 4},
					From: &ast.Ident{
						Position: ast.Position{Off: 0, Len: 3},
						Name:     "foo",
					},
					Select: &ast.Literal{
						Position: ast.Position{Off: 4, Len: 3},
						Value:    value.String("bar"),
					},
				},
				Select: &ast.Literal{
					Position: ast.Position{Off: 8, Len: 3},
					Value:    value.String("baa"),
				},
			},
		},
		{
			input: `foo.bar.baa()`,
			expected: &ast.Call{
				Position: ast.Position{Off: 8, Len: 5},
				From: &ast.Selector{
					Position: ast.Position{Off: 7, Len: 4},
					From: &ast.Selector{
						Position: ast.Position{Off: 3, Len: 4},
						From: &ast.Ident{
							Position: ast.Position{Off: 0, Len: 3},
							Name:     "foo",
						},
						Select: &ast.Literal{
							Position: ast.Position{Off: 4, Len: 3},
							Value:    value.String("bar"),
						},
					},
					Select: &ast.Literal{
						Position: ast.Position{Off: 8, Len: 3},
						Value:    value.String("baa"),
					},
				},
			},
		},
		{
			input: `foo.bar.baa(1)`,
			expected: &ast.Call{
				Position: ast.Position{Off: 8, Len: 6},
				From: &ast.Selector{
					Position: ast.Position{Off: 7, Len: 4},
					From: &ast.Selector{
						Position: ast.Position{Off: 3, Len: 4},
						From: &ast.Ident{
							Position: ast.Position{Off: 0, Len: 3},
							Name:     "foo",
						},
						Select: &ast.Literal{
							Position: ast.Position{Off: 4, Len: 3},
							Value:    value.String("bar"),
						},
					},
					Select: &ast.Literal{
						Position: ast.Position{Off: 8, Len: 3},
						Value:    value.String("baa"),
					},
				},
				Arguments: []ast.Expr{
					&ast.Literal{
						Position: ast.Position{Off: 12, Len: 1},
						Value:    value.Number(1),
					},
				},
			},
		},
		{
			input: `foo.bar.baa[0]`,
			expected: &ast.Index{
				Position: ast.Position{Off: 11, Len: 3},
				From: &ast.Selector{
					Position: ast.Position{Off: 7, Len: 4},
					From: &ast.Selector{
						Position: ast.Position{Off: 3, Len: 4},
						From: &ast.Ident{
							Position: ast.Position{Off: 0, Len: 3},
							Name:     "foo",
						},
						Select: &ast.Literal{
							Position: ast.Position{Off: 4, Len: 3},
							Value:    value.String("bar"),
						},
					},
					Select: &ast.Literal{
						Position: ast.Position{Off: 8, Len: 3},
						Value:    value.String("baa"),
					},
				},
				Index: &ast.Literal{
					Position: ast.Position{Off: 12, Len: 1},
					Value:    value.Number(0),
				},
			},
		},
		{
			input: `foo.bar.baa[0](1)`,
			expected: &ast.Call{
				Position: ast.Position{Off: 13, Len: 4},
				From: &ast.Index{
					Position: ast.Position{Off: 11, Len: 3},
					From: &ast.Selector{
						Position: ast.Position{Off: 7, Len: 4},
						From: &ast.Selector{
							Position: ast.Position{Off: 3, Len: 4},
							From: &ast.Ident{
								Position: ast.Position{Off: 0, Len: 3},
								Name:     "foo",
							},
							Select: &ast.Literal{
								Position: ast.Position{Off: 4, Len: 3},
								Value:    value.String("bar"),
							},
						},
						Select: &ast.Literal{
							Position: ast.Position{Off: 8, Len: 3},
							Value:    value.String("baa"),
						},
					},
					Index: &ast.Literal{
						Position: ast.Position{Off: 12, Len: 1},
						Value:    value.Number(0),
					},
				},
				Arguments: []ast.Expr{
					&ast.Literal{
						Position: ast.Position{Off: 15, Len: 1},
						Value:    value.Number(1),
					},
				},
			},
		},
		{
			input: `[]`,
			expected: &ast.Array{
				Position: ast.Position{Off: 0, Len: 2},
			},
		},
		{
			input: `[1, ]`,
			expected: &ast.Array{
				Position: ast.Position{Off: 0, Len: 5},
				Items: []ast.Expr{
					&ast.Literal{
						Position: ast.Position{Off: 1, Len: 1},
						Value:    value.Number(1),
					},
				},
			},
		},
		{
			input: `[1, 2, 3]`,
			expected: &ast.Array{
				Position: ast.Position{Off: 0, Len: 9},
				Items: []ast.Expr{
					&ast.Literal{
						Position: ast.Position{Off: 1, Len: 1},
						Value:    value.Number(1),
					},
					&ast.Literal{
						Position: ast.Position{Off: 4, Len: 1},
						Value:    value.Number(2),
					},
					&ast.Literal{
						Position: ast.Position{Off: 7, Len: 1},
						Value:    value.Number(3),
					},
				},
			},
		},
		{
			input: `{}`,
			expected: &ast.Object{
				Position: ast.Position{Off: 0, Len: 2},
			},
		},
		{
			input: `{"a": "b", }`,
			expected: &ast.Object{
				Position: ast.Position{Off: 0, Len: 12},
				Items: []ast.ObjectItem{
					{
						Key: &ast.Literal{
							Position: ast.Position{Off: 1, Len: 3},
							Value:    value.String("a"),
						},
						Value: &ast.Literal{
							Position: ast.Position{Off: 6, Len: 3},
							Value:    value.String("b"),
						},
					},
				},
			},
		},
		{
			input: `{a: "b", }`,
			expected: &ast.Object{
				Position: ast.Position{Off: 0, Len: 10},
				Items: []ast.ObjectItem{
					{
						Key: &ast.Literal{
							Position: ast.Position{Off: 1, Len: 1},
							Value:    value.String("a"),
						},
						Value: &ast.Literal{
							Position: ast.Position{Off: 4, Len: 3},
							Value:    value.String("b"),
						},
					},
				},
			},
		},
		{
			input: `{"a": "b", "b": 1, "array": [1,2], "true": true, "false": false}`,
			expected: &ast.Object{
				Position: ast.Position{Off: 0, Len: 64},
				Items: []ast.ObjectItem{
					{
						Key: &ast.Literal{
							Position: ast.Position{Off: 1, Len: 3},
							Value:    value.String("a"),
						},
						Value: &ast.Literal{
							Position: ast.Position{Off: 6, Len: 3},
							Value:    value.String("b"),
						},
					},
					{
						Key: &ast.Literal{
							Position: ast.Position{Off: 11, Len: 3},
							Value:    value.String("b"),
						},
						Value: &ast.Literal{
							Position: ast.Position{Off: 16, Len: 1},
							Value:    value.Number(1),
						},
					},
					{
						Key: &ast.Literal{
							Position: ast.Position{Off: 19, Len: 7},
							Value:    value.String("array"),
						},
						Value: &ast.Array{
							Position: ast.Position{Off: 28, Len: 5},
							Items: []ast.Expr{
								&ast.Literal{
									Position: ast.Position{Off: 29, Len: 1},
									Value:    value.Number(1),
								},
								&ast.Literal{
									Position: ast.Position{Off: 31, Len: 1},
									Value:    value.Number(2),
								},
							},
						},
					},
					{
						Key: &ast.Literal{
							Position: ast.Position{Off: 35, Len: 6},
							Value:    value.String("true"),
						},
						Value: &ast.Literal{
							Position: ast.Position{Off: 43, Len: 4},
							Value:    value.Bool(true),
						},
					},
					{
						Key: &ast.Literal{
							Position: ast.Position{Off: 49, Len: 7},
							Value:    value.String("false"),
						},
						Value: &ast.Literal{
							Position: ast.Position{Off: 58, Len: 5},
							Value:    value.Bool(false),
						},
					},
				},
			},
		},
		{
			input: `({'hello': [1 + 10]})['hello']`,
			expected: &ast.Index{
				Position: ast.Position{Off: 21, Len: 9},
				From: &ast.Parentheses{
					Position: ast.Position{Off: 0, Len: 21},
					Expr: &ast.Object{
						Position: ast.Position{Off: 1, Len: 19},
						Items: []ast.ObjectItem{
							{
								Key: &ast.Literal{
									Position: ast.Position{Off: 2, Len: 7},
									Value:    value.String("hello"),
								},
								Value: &ast.Array{
									Position: ast.Position{Off: 11, Len: 8},
									Items: []ast.Expr{
										&ast.Binary{
											Position: ast.Position{Off: 14, Len: 1},
											Op:       ast.Add,
											LHS: &ast.Literal{
												Position: ast.Position{Off: 12, Len: 1},
												Value:    value.Number(1),
											},
											RHS: &ast.Literal{
												Position: ast.Position{Off: 16, Len: 2},
												Value:    value.Number(10),
											},
										},
									},
								},
							},
						},
					},
				},
				Index: &ast.Literal{
					Position: ast.Position{Off: 22, Len: 7},
					Value:    value.String("hello"),
				},
			},
		},
		{
			input: `({'hello': [1 + 10]}).hello`,
			expected: &ast.Selector{
				Position: ast.Position{Off: 21, Len: 6},
				From: &ast.Parentheses{
					Position: ast.Position{Off: 0, Len: 21},
					Expr: &ast.Object{
						Position: ast.Position{Off: 1, Len: 19},
						Items: []ast.ObjectItem{
							{
								Key: &ast.Literal{
									Position: ast.Position{Off: 2, Len: 7},
									Value:    value.String("hello"),
								},
								Value: &ast.Array{
									Position: ast.Position{Off: 11, Len: 8},
									Items: []ast.Expr{
										&ast.Binary{
											Position: ast.Position{Off: 14, Len: 1},
											Op:       ast.Add,
											LHS: &ast.Literal{
												Position: ast.Position{Off: 12, Len: 1},
												Value:    value.Number(1),
											},
											RHS: &ast.Literal{
												Position: ast.Position{Off: 16, Len: 2},
												Value:    value.Number(10),
											},
										},
									},
								},
							},
						},
					},
				},
				Select: &ast.Literal{
					Position: ast.Position{Off: 22, Len: 5},
					Value:    value.String("hello"),
				},
			},
		},
		{
			input: "123 - 123",
			expected: &ast.Binary{
				Position: ast.Position{Off: 4, Len: 1},
				Op:       ast.Subtract,
				LHS: &ast.Literal{
					Position: ast.Position{Len: 3},
					Value:    value.Number(123),
				},
				RHS: &ast.Literal{
					Position: ast.Position{Off: 6, Len: 3},
					Value:    value.Number(123),
				},
			},
		},
		{
			input: "123 + 123",
			expected: &ast.Binary{
				Position: ast.Position{Off: 4, Len: 1},
				Op:       ast.Add,
				LHS: &ast.Literal{
					Position: ast.Position{Len: 3},
					Value:    value.Number(123),
				},
				RHS: &ast.Literal{
					Position: ast.Position{Off: 6, Len: 3},
					Value:    value.Number(123),
				},
			},
		},
		{
			input: "123 * 123",
			expected: &ast.Binary{
				Position: ast.Position{Off: 4, Len: 1},
				Op:       ast.Multiply,
				LHS: &ast.Literal{
					Position: ast.Position{Len: 3},
					Value:    value.Number(123),
				},
				RHS: &ast.Literal{
					Position: ast.Position{Off: 6, Len: 3},
					Value:    value.Number(123),
				},
			},
		},
		{
			input: "123 / 123",
			expected: &ast.Binary{
				Position: ast.Position{Off: 4, Len: 1},
				Op:       ast.Divide,
				LHS: &ast.Literal{
					Position: ast.Position{Len: 3},
					Value:    value.Number(123),
				},
				RHS: &ast.Literal{
					Position: ast.Position{Off: 6, Len: 3},
					Value:    value.Number(123),
				},
			},
		},
		{
			input: "123 % 123",
			expected: &ast.Binary{
				Position: ast.Position{Off: 4, Len: 1},
				Op:       ast.Modulo,
				LHS: &ast.Literal{
					Position: ast.Position{Len: 3},
					Value:    value.Number(123),
				},
				RHS: &ast.Literal{
					Position: ast.Position{Off: 6, Len: 3},
					Value:    value.Number(123),
				},
			},
		},
		{
			input: "123 || 123",
			expected: &ast.Binary{
				Position: ast.Position{Off: 4, Len: 2},
				Op:       ast.Or,
				LHS: &ast.Literal{
					Position: ast.Position{Len: 3},
					Value:    value.Number(123),
				},
				RHS: &ast.Literal{
					Position: ast.Position{Off: 7, Len: 3},
					Value:    value.Number(123),
				},
			},
		},
		{
			input: "123 && 123",
			expected: &ast.Binary{
				Position: ast.Position{Off: 4, Len: 2},
				Op:       ast.And,
				LHS: &ast.Literal{
					Position: ast.Position{Len: 3},
					Value:    value.Number(123),
				},
				RHS: &ast.Literal{
					Position: ast.Position{Off: 7, Len: 3},
					Value:    value.Number(123),
				},
			},
		},
		{
			input: "123 == 123",
			expected: &ast.Binary{
				Position: ast.Position{Off: 4, Len: 2},
				Op:       ast.Equal,
				LHS: &ast.Literal{
					Position: ast.Position{Len: 3},
					Value:    value.Number(123),
				},
				RHS: &ast.Literal{
					Position: ast.Position{Off: 7, Len: 3},
					Value:    value.Number(123),
				},
			},
		},
		{
			input: "123 != 123",
			expected: &ast.Binary{
				Position: ast.Position{Off: 4, Len: 2},
				Op:       ast.NotEqual,
				LHS: &ast.Literal{
					Position: ast.Position{Len: 3},
					Value:    value.Number(123),
				},
				RHS: &ast.Literal{
					Position: ast.Position{Off: 7, Len: 3},
					Value:    value.Number(123),
				},
			},
		},
		{
			input: "123 < 123",
			expected: &ast.Binary{
				Position: ast.Position{Off: 4, Len: 1},
				Op:       ast.LessThan,
				LHS: &ast.Literal{
					Position: ast.Position{Len: 3},
					Value:    value.Number(123),
				},
				RHS: &ast.Literal{
					Position: ast.Position{Off: 6, Len: 3},
					Value:    value.Number(123),
				},
			},
		},
		{
			input: "123 <= 123",
			expected: &ast.Binary{
				Position: ast.Position{Off: 4, Len: 2},
				Op:       ast.LessThanEqual,
				LHS: &ast.Literal{
					Position: ast.Position{Len: 3},
					Value:    value.Number(123),
				},
				RHS: &ast.Literal{
					Position: ast.Position{Off: 7, Len: 3},
					Value:    value.Number(123),
				},
			},
		},
		{
			input: "123 > 123",
			expected: &ast.Binary{
				Position: ast.Position{Off: 4, Len: 1},
				Op:       ast.GreaterThan,
				LHS: &ast.Literal{
					Position: ast.Position{Len: 3},
					Value:    value.Number(123),
				},
				RHS: &ast.Literal{
					Position: ast.Position{Off: 6, Len: 3},
					Value:    value.Number(123),
				},
			},
		},
		{
			input: "123 >= 123",
			expected: &ast.Binary{
				Position: ast.Position{Off: 4, Len: 2},
				Op:       ast.GreaterThanEqual,
				LHS: &ast.Literal{
					Position: ast.Position{Len: 3},
					Value:    value.Number(123),
				},
				RHS: &ast.Literal{
					Position: ast.Position{Off: 7, Len: 3},
					Value:    value.Number(123),
				},
			},
		},
		{
			input: `"hello \${{ \"world\" }}"`,
			expected: &ast.Literal{
				Position: ast.Position{Off: 0, Len: 25},
				Value:    value.String(`hello ${{ "world" }}`),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.input, func(t *testing.T) {
			p := New(tc.input, tc.options...)
			expr, err := p.Parse()
			assert.NoError(t, err)
			assert.Equal(t, tc.expected, expr)

			// another call to Parse() should EOF
			_, err = p.Parse()
			assert.ErrorIs(t, err, io.EOF)
		})
	}
}

func TestParserInvalid(t *testing.T) {
	tests := []struct {
		input    string
		expected ast.Expr
		error    *Error
		options  []Option
	}{
		{
			input:    `123.12e`,
			expected: nil,
			error:    &Error{Len: 7, Type: lexer.String, Err: fmt.Errorf(`parsing number: invalid number`)},
		},
		{
			input:    `'invalid single quote str\ping'`,
			expected: nil,
			error:    &Error{Len: 31, Type: lexer.String, Err: fmt.Errorf(`parsing string: invalid escape: \p`)},
		},
		{
			input:    `"invalid doub;e quote \z string"`,
			expected: nil,
			error:    &Error{Len: 32, Type: lexer.String, Err: fmt.Errorf(`parsing string: invalid escape: \z`)},
		},
		{
			input:    `"template with outside invalid str\ping ${{ 'hi' }}"`,
			expected: nil,
			error:    &Error{Off: 0, Len: 40, Type: lexer.String, Err: fmt.Errorf(`parsing string in template: invalid escape: \p`)},
		},
		{
			input:    `${{ "foo" }}`,
			expected: nil,
			error:    &Error{Len: 1, Type: lexer.String, Err: fmt.Errorf(`template expression can only appear in strings`)},
		},
		{
			input:    `"${{ "invalid \e" }}"`,
			expected: &ast.Template{Position: ast.Position{Len: 20}, Exprs: []ast.Expr{nil}},
			error:    &Error{Off: 5, Len: 12, Type: lexer.String, Err: fmt.Errorf(`parsing string: invalid escape: \e`)},
		},
		{
			input:    `?`,
			expected: nil,
			error:    &Error{Len: 1, Type: lexer.String, Err: fmt.Errorf(`expecting unary expression`)},
		},
		{
			input:    `foo.bar?`,
			expected: &ast.Selector{Position: ast.Position{Off: 3, Len: 4}, From: &ast.Ident{Position: ast.Position{Len: 3}, Name: "foo"}, Select: &ast.Literal{Position: ast.Position{Off: 4, Len: 3}, Value: value.String("bar")}},
			error:    &Error{Off: 7, Len: 1, Type: lexer.String, Err: fmt.Errorf(`unexpected error`)},
		},
		{
			input:    `foo.>`,
			expected: nil,
			error:    &Error{Off: 4, Len: 1, Type: lexer.String, Err: fmt.Errorf(`expected ident, got >`)},
		},
		{
			input:    `( 1 ]`,
			expected: &ast.Parentheses{Position: ast.Position{Off: 0, Len: 5}, Expr: &ast.Literal{Position: ast.Position{Off: 2, Len: 1}, Value: value.Number(1)}},
			error:    &Error{Off: 4, Len: 1, Type: lexer.String, Err: fmt.Errorf(`expected ), got ]`)},
		},
		{
			input: `foo.bob?`,
			expected: &ast.Selector{
				Position: ast.Position{Off: 3, Len: 4},
				From:     &ast.Ident{Position: ast.Position{Off: 0, Len: 3}, Name: "foo"},
				Select: &ast.Literal{
					Position: ast.Position{Off: 4, Len: 3},
					Value:    value.String("bob"),
				},
			},
			error: &Error{Off: 7, Len: 1, Type: lexer.String, Err: fmt.Errorf(`unexpected error`)},
		},
	}

	for _, tc := range tests {
		t.Run(tc.input, func(t *testing.T) {
			p := New(tc.input, tc.options...)
			expr, err := p.Parse()
			require.Error(t, err)
			assert.Equal(t, tc.error.Off, err.(*Error).Off, "offset")
			assert.Equal(t, tc.error.Len, err.(*Error).Len, "length")
			assert.ErrorContains(t, err.(*Error), tc.error.Err.Error())
			assert.Equal(t, tc.expected, expr)
		})
	}
}

func TestParseInterOpTemplateString(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected ast.Expr
	}{
		{
			name:  "empty string",
			input: "",
			expected: &ast.Literal{
				Position: ast.Position{Off: 0, Len: 0},
				Value:    value.String(""),
			},
		},
		{
			name:  "dollar",
			input: "$",
			expected: &ast.Literal{
				Position: ast.Position{Off: 0, Len: 1},
				Value:    value.String("$"),
			},
		},
		{
			name:  "literals and ident",
			input: `a ${{ b }} c`,
			expected: &ast.Template{
				Position: ast.Position{Off: 0, Len: 12},
				Exprs: []ast.Expr{
					&ast.Literal{
						Position: ast.Position{Off: 0, Len: 2},
						Value:    value.String("a "),
					},
					&ast.Ident{
						Position: ast.Position{Off: 6, Len: 1},
						Name:     "b",
					},
					&ast.Literal{
						Position: ast.Position{Off: 10, Len: 2},
						Value:    value.String(" c"),
					},
				},
			},
		},
		{
			name:  "incomplete expression tag",
			input: "${",
			expected: &ast.Literal{
				Position: ast.Position{Off: 0, Len: 2},
				Value:    value.String("${"),
			},
		},
		{
			name:  "all the expressions",
			input: `${{a}} b ${{ c["${{"d"}}"] }} e ${{f}}`,
			expected: &ast.Template{
				Position: ast.Position{Off: 0, Len: 38},
				Exprs: []ast.Expr{
					&ast.Ident{
						Position: ast.Position{Off: 3, Len: 1},
						Name:     "a",
					},
					&ast.Literal{
						Position: ast.Position{Off: 6, Len: 3},
						Value:    value.String(" b "),
					},
					&ast.Index{
						Position: ast.Position{Off: 14, Len: 12},
						From: &ast.Ident{
							Position: ast.Position{Off: 13, Len: 1},
							Name:     "c",
						},
						Index: &ast.Template{
							Position: ast.Position{Off: 15, Len: 10},
							Exprs: []ast.Expr{
								&ast.Literal{
									Position: ast.Position{Off: 19, Len: 3},
									Value:    value.String("d"),
								},
							},
						},
					},
					&ast.Literal{
						Position: ast.Position{Off: 29, Len: 3},
						Value:    value.String(" e "),
					},
					&ast.Ident{
						Position: ast.Position{Off: 35, Len: 1},
						Name:     "f",
					},
				},
			},
		},
		{
			name:  "consecutive expressions",
			input: `${{ trueValue }}${{ falseValue }}`,
			expected: &ast.Template{
				Position: ast.Position{Off: 0, Len: 33},
				Exprs: []ast.Expr{
					&ast.Ident{
						Position: ast.Position{Off: 4, Len: 9},
						Name:     "trueValue",
					},
					&ast.Ident{
						Position: ast.Position{Off: 20, Len: 10},
						Name:     "falseValue",
					},
				},
			},
		},
		{
			name:  "no expressions",
			input: `hello world`,
			expected: &ast.Literal{
				Position: ast.Position{Off: 0, Len: 11},
				Value:    value.String("hello world"),
			},
		},
		{
			name:  "not a string template if only an expression",
			input: `${{ 1 + 2 }}`,
			expected: &ast.Binary{
				Position: ast.Position{Off: 6, Len: 1},
				LHS: &ast.Literal{
					Position: ast.Position{Off: 4, Len: 1},
					Value:    value.Number(1),
				},
				Op: "+",
				RHS: &ast.Literal{
					Position: ast.Position{Off: 8, Len: 1},
					Value:    value.Number(2),
				},
			},
		},
		{
			name:  "literal and literal in expression",
			input: `a ${{ "b" }} c`,
			expected: &ast.Template{
				Position: ast.Position{Off: 0, Len: 14},
				Exprs: []ast.Expr{
					&ast.Literal{
						Position: ast.Position{Off: 0, Len: 2},
						Value:    value.String("a "),
					},
					&ast.Literal{
						Position: ast.Position{Off: 6, Len: 3},
						Value:    value.String("b"),
					},
					&ast.Literal{
						Position: ast.Position{Off: 12, Len: 2},
						Value:    value.String(" c"),
					},
				},
			},
		},
		{
			name:  "expression inside expression",
			input: `foo ${{ "hello ${{ "world" }}" }}`,
			expected: &ast.Template{
				Position: ast.Position{Off: 0, Len: 33},
				Exprs: []ast.Expr{
					&ast.Literal{
						Position: ast.Position{Off: 0, Len: 4},
						Value:    value.String("foo "),
					},
					&ast.Template{
						Position: ast.Position{Off: 8, Len: 22},
						Exprs: []ast.Expr{
							&ast.Literal{
								Position: ast.Position{Off: 8, Len: 7},
								Value:    value.String("hello "),
							},
							&ast.Literal{
								Position: ast.Position{Off: 19, Len: 7},
								Value:    value.String("world"),
							},
						},
					},
				},
			},
		},
		{
			name:  "literal between expressions",
			input: `${{ "1" }} b ${{ "2" }}`,
			expected: &ast.Template{
				Position: ast.Position{Off: 0, Len: 23},
				Exprs: []ast.Expr{
					&ast.Literal{
						Position: ast.Position{Off: 4, Len: 3},
						Value:    value.String("1"),
					},
					&ast.Literal{
						Position: ast.Position{Off: 10, Len: 3},
						Value:    value.String(" b "),
					},
					&ast.Literal{
						Position: ast.Position{Off: 17, Len: 3},
						Value:    value.String("2"),
					},
				},
			},
		},
		{
			name:  "complex example",
			input: `SECRET=${{ inputs.secret_override }}; echo \"{\\"name\\":\\"secret\\",\\"value\\":\\"${SECRET}\\"}" >${{ output_file }}`,
			expected: &ast.Template{
				Position: ast.Position{Off: 0, Len: 119},
				Exprs: []ast.Expr{
					&ast.Literal{
						Position: ast.Position{Off: 0, Len: 7},
						Value:    value.String("SECRET="),
					},
					&ast.Selector{
						Position: ast.Position{Off: 17, Len: 16},
						From: &ast.Ident{
							Position: ast.Position{Off: 11, Len: 6},
							Name:     "inputs",
						},
						Select: &ast.Literal{
							Position: ast.Position{Off: 18, Len: 15},
							Value:    value.String("secret_override"),
						},
					},
					&ast.Literal{
						Position: ast.Position{Off: 36, Len: 65},
						Value:    value.String(`; echo \"{\\"name\\":\\"secret\\",\\"value\\":\\"${SECRET}\\"}" >`),
					},
					&ast.Ident{
						Position: ast.Position{Off: 105, Len: 11},
						Name:     "output_file",
					},
				},
			},
		},
		{
			name:  "escaped expression",
			input: `hello ${{ '${{ "world" }}' }}`,
			expected: &ast.Template{
				Position: ast.Position{Off: 0, Len: 29},
				Exprs: []ast.Expr{
					&ast.Literal{
						Position: ast.Position{Off: 0, Len: 6},
						Value:    value.String(`hello `),
					},
					&ast.Literal{
						Position: ast.Position{Off: 10, Len: 16},
						Value:    value.String(`${{ "world" }}`),
					},
				},
			},
		},
		{
			name:  "double quotes are literals",
			input: `"hello ${{ 1 }}"`,
			expected: &ast.Template{
				Position: ast.Position{Off: 0, Len: 16},
				Exprs: []ast.Expr{
					&ast.Literal{
						Position: ast.Position{Off: 0, Len: 7},
						Value:    value.String(`"hello `),
					},
					&ast.Literal{
						Position: ast.Position{Off: 11, Len: 1},
						Value:    value.Number(1),
					},
					&ast.Literal{
						Position: ast.Position{Off: 15, Len: 1},
						Value:    value.String(`"`),
					},
				},
			},
		},
		{
			name:  "escapes $",
			input: `hello \${{ "world" }}`,
			expected: &ast.Literal{
				Position: ast.Position{Off: 0, Len: 21},
				Value:    value.String(`hello ${{ "world" }}`),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			expr, err := New(tc.input, WithInteroperabilityMode()).Parse()
			if tc.expected == nil {
				assert.ErrorIs(t, err, io.EOF)
			} else {
				assert.NoError(t, err)
			}
			require.Equal(t, tc.expected, expr, expr)
		})
	}
}
