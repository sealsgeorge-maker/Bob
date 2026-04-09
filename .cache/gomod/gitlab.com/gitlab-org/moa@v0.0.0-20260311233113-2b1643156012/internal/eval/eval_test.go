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

func TestEval(t *testing.T) {
	const (
		child = 1 << iota
		parent
	)

	tests := []struct {
		input  string
		result value.Value
		error  string
	}{
		// valid
		{`1`, value.Number(1), ""},
		{`+1`, value.Number(1), ""},
		{`+-1`, value.Number(-1), ""},
		{`++1`, value.Number(1), ""},
		{`-1`, value.Number(-1), ""},
		{`-+1`, value.Number(-1), ""},
		{`--1`, value.Number(1), ""},
		{`1 + 1`, value.Number(2), ""},
		{`1 + 1.5`, value.Number(2.5), ""},
		{`1 + -1.5`, value.Number(-0.5), ""},
		{`2 / 2`, value.Number(1), ""},
		{`2 * 2 / 2`, value.Number(2), ""},
		{`4 * 8 / 4 - 2 + 1 / 2`, value.Number(6.5), ""},
		{`4 * 8 / (4 - 2) + 1 / 2`, value.Number(16.5), ""},
		{`11 % 2`, value.Number(1), ""},
		{`12 % 2`, value.Number(0), ""},
		{`10 % 15`, value.Number(10), ""},
		{`0 % 6`, value.Number(0), ""},
		{`-10 % -3`, value.Number(-1), ""},
		{`"foo"`, value.String("foo"), ""},
		{`"foo" + 'bar'`, value.String("foobar"), ""},
		{`[1, 2, 'foo' + 'bar']`, value.NewList(value.Number(1), value.Number(2), value.String("foobar")), ""},
		{`[1, 2][1] + 5`, value.Number(7), ""},
		{`{foo: "bar"}`, value.MustMap(value.String("foo"), value.String("bar")), ""},
		{`'foo' + {foo: "bar"}['foo']`, value.String("foobar"), ""},
		{`0 || 'foo'`, value.String("foo"), ""},
		{`1 || 'foo'`, value.Number(1), ""},
		{`ctx.bingo || 'foo'`, value.Number(5).WithMarks(child), ""},
		{`ctx[(dad)]`, value.Number(44).WithMarks(parent), ""},
		{`ctx[dad]`, value.Number(44).WithMarks(parent), ""},
		{`dad`, value.String("bandit"), ""},
		{`0 && 'foo'`, value.Number(0), ""},
		{`1 && 'foo'`, value.String("foo"), ""},
		{`1 == 1`, value.Bool(true), ""},
		{`1 != 1`, value.Bool(false), ""},
		{`1 != 0`, value.Bool(true), ""},
		{`1 > 1`, value.Bool(false), ""},
		{`1 >= 1`, value.Bool(true), ""},
		{`0 > 1`, value.Bool(false), ""},
		{`0 >= 1`, value.Bool(false), ""},
		{`0 < 1`, value.Bool(true), ""},
		{`0 <= 1`, value.Bool(true), ""},
		{`1 < 1`, value.Bool(false), ""},
		{`1 <= 1`, value.Bool(true), ""},
		{`true`, value.Bool(true), ""},
		{`false`, value.Bool(false), ""},
		{`!0`, value.Bool(true), ""},
		{`!1`, value.Bool(false), ""},
		{`!'foo'`, value.Bool(false), ""},
		{`!!'foo'`, value.Bool(true), ""},
		{`!''`, value.Bool(true), ""},
		{`!!''`, value.Bool(false), ""},
		{`"${{ 'foo' }}"`, value.String("foo"), ""},
		{`"${{ str(ctx.bingo) }}"`, value.String("5").WithMarks(child), ""},
		{`'foo' + "${{ {bar:'bar'}['bar'][1] + "." }}"`, value.String("fooa."), ""},
		{`'foo' + '${{ \'bar\' + "." }}'`, value.String(`foo${{ 'bar' + "." }}`), ""},
		{`min(ctx.bluey, ctx.bingo, ctx.chilli, ctx.bandit)`, value.Number(5).WithMarks(child), ""},
		{`ctx.chilli + min(ctx.bingo)`, value.Number(47).WithMarks(child | parent), ""},
		{`str({foo: ctx.chilli}, ".")`, value.String(`{"foo": 42}.`).WithMarks(parent), ""},
		{`{uncomputed: 123}`, value.MustMap(value.String("uncomputed"), value.Number(123)), ""},
		{`{(uncomputed): 123}`, value.MustMap(value.String("computed"), value.Number(123)), ""},
		{`true || ctx.unknown`, value.Bool(true), ""},
		{`false && ctx.unknown`, value.Bool(false), ""},

		// automatic coercing non-strings to strings in templates
		{`"${{ null }}"`, value.String("<null>"), ""},
		{`"${{ true }}"`, value.String("true"), ""},
		{`"${{ 123 }}"`, value.String("123"), ""},
		{`"${{ 123.456 }}"`, value.String("123.456"), ""},
		{`"${{ [1, "a", false] }}"`, value.String(`[1, "a", false]`), ""},
		{`"${{ {"foo": 1, "bar": "a"} }}"`, value.String(`{"foo": 1, "bar": "a"}`), ""},

		// invalid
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
				if v.LessThan(m).Truthy() {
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
	params := value.MustMap(
		value.String("Origin"), value.String("MOW"),
		value.String("Country"), value.String("RU"),
		value.String("Value"), value.Number(100),
		value.String("Adults"), value.Number(1),
	)

	expr, err := parser.New(`(Origin == "MOW" || Country == "RU") && (Value >= 100 || Adults == 1)`).Parse()
	if err != nil {
		b.Fatalf("parse error: %s", err)
	}

	var out value.Value
	for b.Loop() {
		out, err = Eval(expr, params)
	}

	require.NoError(b, err)
	require.Equal(b, value.BoolKind, out.Kind())
	require.True(b, out.Truthy())
}
