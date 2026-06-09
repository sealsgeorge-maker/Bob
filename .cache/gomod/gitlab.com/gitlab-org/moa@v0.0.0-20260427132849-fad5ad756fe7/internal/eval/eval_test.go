package eval

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/moa/ast"
	"gitlab.com/gitlab-org/moa/internal/parser"
	"gitlab.com/gitlab-org/moa/value"
)

func TestEval_MarksAndPositions(t *testing.T) {
	const (
		child = 1 << iota
		parent
	)

	tests := []struct {
		input  string
		result value.Value
		error  string
	}{
		// Mark propagation through expressions
		{`ctx.bingo || 'foo'`, value.Number(5).WithMarks(child), ""},
		{`ctx[(dad)]`, value.Number(44).WithMarks(parent), ""},
		{`ctx[dad]`, value.Number(44).WithMarks(parent), ""},
		{`"${{ str(ctx.bingo) }}"`, value.String("5").WithMarks(child), ""},
		{`min(ctx.bluey, ctx.bingo, ctx.chilli, ctx.bandit)`, value.Number(5).WithMarks(child), ""},
		{`ctx.chilli + min(ctx.bingo)`, value.Number(47).WithMarks(child | parent), ""},
		{`str({foo: ctx.chilli}, ".")`, value.String(`{"foo": 42}.`).WithMarks(parent), ""},

		// Error positions (offset:length)
		{`6 % 0`, value.Null(), "division by zero at 2:1"},
		{`unknown`, value.Null(), "identifier: attribute not found at 0:7"},
		{`ctx.unknown < 1`, value.Null(), "attribute not found at 3:8"},
		{`0001 + 'hi'`, value.Null(), "invalid kind: number + string unsupported at 5:1"},
		{`+"hi"`, value.Null(), "invalid kind: unary + only supported on numbers at 0:1"},
		{`[1, 2] + [3, 4]`, value.Null(), "invalid kind: array + array unsupported at 7:1"},
		{`{a: 'b'} + {c: 'd'}`, value.Null(), "invalid kind: object + object unsupported at 9:1"},
		{`{123: 123}`, value.Null(), "must evaluate to string at 1:3"},
		{`[{foo: {foo: []}}][0]['foo'].foo('hi')`, value.Null(), "invalid kind: cannot call on type array at 29:9"},
		{`min`, value.Null(), "cannot use function as value at 0:3"},
		{`{fn: min}`, value.Null(), "cannot use function as value at 5:3"},
		{`{fn: min}['fn'](1)`, value.Null(), "cannot use function as value at 5:3"},
		{`ctx.unknown || 'foo'`, value.Null(), "attribute not found at 3:8"},
		{`ctx.arr[5] || 'foo'`, value.Null(), "array index out of range at 7:3"},
	}

	env := value.MustMap(
		value.String("ctx"), value.MustMap(
			value.String("bluey"), value.Number(7).WithMarks(child),
			value.String("bingo"), value.Number(5).WithMarks(child),
			value.String("chilli"), value.Number(42).WithMarks(parent),
			value.String("bandit"), value.Number(44).WithMarks(parent),
			value.String("arr"), value.NewList(value.String("foo"), value.String("bar")),
		),
		value.String("dad"), value.String("bandit"),
		value.String("min"), value.Func(func(v ...value.Value) (value.Value, error) {
			if len(v) == 0 {
				return value.Null(), nil
			}
			if len(v) == 1 {
				return v[0], nil
			}
			m := v[0]
			for _, v := range v[1:] {
				less, err := v.LessThan(m)
				if err != nil {
					return value.Null(), err
				}
				if less.Truthy() {
					m = v
				}
			}
			return m, nil
		}),
		value.String("str"), value.Func(func(v ...value.Value) (value.Value, error) {
			var sb strings.Builder
			var marks uint16

			for _, v := range v {
				sb.WriteString(v.String())
				marks |= v.Marks(true)
			}

			return value.String(sb.String()).WithMarks(marks), nil
		}),
		value.String("uncomputed"), value.String("computed"),
	)

	for _, tc := range tests {
		t.Run(tc.input, func(t *testing.T) {
			p := parser.New(tc.input)
			expr, err := p.Parse()
			require.NoError(t, err, tc.input)

			result, err := Eval(expr, env)
			if tc.error != "" {
				require.ErrorContains(t, err, tc.error)
			} else {
				require.NoError(t, err, tc.input)
			}
			require.Equal(t, tc.result, result, tc.input)
		})
	}
}

func TestUnaryOp(t *testing.T) {
	tests := []struct {
		op  ast.Op
		lhs value.Value
		eq  value.Value
	}{
		{ast.Add, value.Number(1), value.Number(1)},
		{ast.Subtract, value.Number(1), value.Number(-1)},
		{ast.Subtract, value.Number(-1), value.Number(1)},
		{ast.Not, value.Bool(true), value.Bool(false)},
		{ast.Not, value.Bool(false), value.Bool(true)},
		{ast.Not, value.Number(1), value.Bool(false)},
		{ast.Not, value.Number(0), value.Bool(true)},
	}

	for _, tc := range tests {
		t.Run(fmt.Sprintf("%v %v", tc.op, tc.lhs), func(t *testing.T) {
			val, err := UnaryOp(tc.op, tc.lhs)
			require.NoError(t, err)
			require.Equal(t, tc.eq, val)
		})
	}

	t.Run("invalid op", func(t *testing.T) {
		_, err := UnaryOp(ast.Or, value.Number(1))
		require.Error(t, err)
	})

	t.Run("add not number", func(t *testing.T) {
		_, err := UnaryOp(ast.Add, value.String("1"))
		require.Error(t, err)
	})

	t.Run("subtract not number", func(t *testing.T) {
		_, err := UnaryOp(ast.Subtract, value.String("1"))
		require.Error(t, err)
	})

	t.Run("subtract bool", func(t *testing.T) {
		_, err := UnaryOp(ast.Subtract, value.Bool(false))
		require.Error(t, err)
	})
}

func TestBinaryOp(t *testing.T) {
	tests := []struct {
		lhs value.Value
		op  ast.Op
		rhs value.Value
		eq  value.Value
	}{
		{value.Bool(true), ast.Or, value.Bool(false), value.Bool(true)},
		{value.Bool(false), ast.Or, value.Bool(true), value.Bool(true)},

		{value.Bool(true), ast.And, value.Bool(false), value.Bool(false)},
		{value.Bool(true), ast.And, value.Bool(true), value.Bool(true)},

		{value.Bool(true), ast.Equal, value.Bool(true), value.Bool(true)},
		{value.Bool(true), ast.Equal, value.Bool(false), value.Bool(false)},
		{value.Bool(false), ast.Equal, value.Bool(true), value.Bool(false)},

		{value.Bool(true), ast.NotEqual, value.Bool(true), value.Bool(false)},
		{value.Bool(true), ast.NotEqual, value.Bool(false), value.Bool(true)},
		{value.Bool(false), ast.NotEqual, value.Bool(true), value.Bool(true)},

		{value.Bool(true), ast.LessThan, value.Bool(true), value.Bool(false)},
		{value.Bool(true), ast.LessThan, value.Bool(false), value.Bool(false)},
		{value.Bool(false), ast.LessThan, value.Bool(true), value.Bool(true)},

		{value.Bool(true), ast.LessThanEqual, value.Bool(true), value.Bool(true)},
		{value.Bool(true), ast.LessThanEqual, value.Bool(false), value.Bool(false)},
		{value.Bool(false), ast.LessThanEqual, value.Bool(true), value.Bool(true)},

		{value.Bool(true), ast.GreaterThan, value.Bool(true), value.Bool(false)},
		{value.Bool(true), ast.GreaterThan, value.Bool(false), value.Bool(true)},
		{value.Bool(false), ast.GreaterThan, value.Bool(true), value.Bool(false)},

		{value.Bool(true), ast.GreaterThanEqual, value.Bool(true), value.Bool(true)},
		{value.Bool(true), ast.GreaterThanEqual, value.Bool(false), value.Bool(true)},
		{value.Bool(false), ast.GreaterThanEqual, value.Bool(true), value.Bool(false)},

		{value.Number(1), ast.Add, value.Number(1), value.Number(2)},
		{value.String("foo"), ast.Add, value.String("bar"), value.String("foobar")},
		{value.Number(2), ast.Subtract, value.Number(1), value.Number(1)},
		{value.Number(2), ast.Multiply, value.Number(2), value.Number(4)},
		{value.Number(2), ast.Divide, value.Number(2), value.Number(1)},
		{value.Number(2), ast.Modulo, value.Number(2), value.Number(0)},
	}

	for _, tc := range tests {
		t.Run(fmt.Sprintf("%v %v %v", tc.lhs, tc.op, tc.rhs), func(t *testing.T) {
			val, err := BinaryOp(tc.lhs, tc.op, tc.rhs)
			require.NoError(t, err)
			require.Equal(t, tc.eq, val)
		})
	}

	t.Run("invalid op", func(t *testing.T) {
		_, err := BinaryOp(value.Number(1), ast.Not, value.Number(1))
		require.Error(t, err)
	})
}

func BenchmarkEval(b *testing.B) {
	benchmarks := []struct {
		name  string
		input string
		env   value.Value
	}{
		{
			name:  "comparisons_and_logic",
			input: `(Origin == "MOW" || Country == "RU") && (Value >= 100 || Adults == 1)`,
			env: value.MustMap(
				value.String("Origin"), value.String("MOW"),
				value.String("Country"), value.String("RU"),
				value.String("Value"), value.Number(100),
				value.String("Adults"), value.Number(1),
			),
		},
		{
			name:  "arithmetic",
			input: `(price * quantity - discount) % 7 + tax / 2`,
			env: value.MustMap(
				value.String("price"), value.Number(49.99),
				value.String("quantity"), value.Number(3),
				value.String("discount"), value.Number(10),
				value.String("tax"), value.Number(8.5),
			),
		},
		{
			name:  "property_access",
			input: `user.address.city == "NYC" && user.scores[0] > 90`,
			env: value.MustMap(
				value.String("user"), value.MustMap(
					value.String("address"), value.MustMap(
						value.String("city"), value.String("NYC"),
					),
					value.String("scores"), value.NewList(
						value.Number(95), value.Number(87),
					),
				),
			),
		},
		{
			name:  "string_concat",
			input: `"Hello, " + name + "! You have " + str(count) + " items."`,
			env: value.MustMap(
				value.String("name"), value.String("Alice"),
				value.String("count"), value.Number(42),
				value.String("str"), value.Func(func(v ...value.Value) (value.Value, error) {
					return value.String(v[0].String()), nil
				}),
			),
		},
		{
			name:  "template",
			input: `"Hello, ${{ name }}! You have ${{ str(count) }} items."`,
			env: value.MustMap(
				value.String("name"), value.String("Alice"),
				value.String("count"), value.Number(42),
				value.String("str"), value.Func(func(v ...value.Value) (value.Value, error) {
					return value.String(v[0].String()), nil
				}),
			),
		},
		{
			name:  "function_calls",
			input: `min(a, max(b, c)) + double(x)`,
			env: value.MustMap(
				value.String("a"), value.Number(5),
				value.String("b"), value.Number(10),
				value.String("c"), value.Number(3),
				value.String("x"), value.Number(7),
				value.String("min"), value.Func(func(v ...value.Value) (value.Value, error) {
					a, _ := v[0].Float()
					b, _ := v[1].Float()
					if a < b {
						return v[0], nil
					}
					return v[1], nil
				}),
				value.String("max"), value.Func(func(v ...value.Value) (value.Value, error) {
					a, _ := v[0].Float()
					b, _ := v[1].Float()
					if a > b {
						return v[0], nil
					}
					return v[1], nil
				}),
				value.String("double"), value.Func(func(v ...value.Value) (value.Value, error) {
					f, _ := v[0].Float()
					return value.Number(f * 2), nil
				}),
			),
		},
		{
			name:  "array_and_object_literals",
			input: `[1, 2, 3][idx] + {"a": 10, "b": 20}[key]`,
			env: value.MustMap(
				value.String("idx"), value.Number(1),
				value.String("key"), value.String("b"),
			),
		},
	}

	for _, bm := range benchmarks {
		expr, err := parser.New(bm.input).Parse()
		if err != nil {
			b.Fatalf("parse error in %s: %s", bm.name, err)
		}

		b.Run(bm.name, func(b *testing.B) {
			var out value.Value
			for b.Loop() {
				out, err = Eval(expr, bm.env)
			}

			require.NoError(b, err)
			_ = out
		})
	}
}
