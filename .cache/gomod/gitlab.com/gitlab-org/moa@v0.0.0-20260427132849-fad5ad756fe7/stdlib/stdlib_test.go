package stdlib

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/gitlab-org/moa/internal/eval"
	"gitlab.com/gitlab-org/moa/internal/parser"
	"gitlab.com/gitlab-org/moa/value"
)

func TestEnv(t *testing.T) {
	env := NewEnv()
	env.RegisterFunction(Function{
		Name:   "greet",
		Params: []Param{{Name: "name", Kind: value.StringKind}},
		Impl: func(v ...value.Value) (value.Value, error) {
			return value.String("hi " + v[0].String()), nil
		},
	})
	env.AddContext("foo", value.String("bar"))
	env.AddContext("num", value.Number(42))

	t.Run("Len", func(t *testing.T) {
		assert.Equal(t, 2, env.Len())
	})

	t.Run("Attr context", func(t *testing.T) {
		v, err := env.Attr("foo")
		require.NoError(t, err)
		assert.Equal(t, value.String("bar"), v)
	})

	t.Run("Attr function", func(t *testing.T) {
		v, err := env.Attr("greet")
		require.NoError(t, err)
		assert.Equal(t, value.FuncKind, v.Kind())
	})

	t.Run("Attr not found", func(t *testing.T) {
		_, err := env.Attr("missing")
		assert.ErrorIs(t, err, value.ErrAttributeNotFound)
	})

	t.Run("Get string key", func(t *testing.T) {
		v, err := env.Get(value.String("foo"))
		require.NoError(t, err)
		assert.Equal(t, value.String("bar"), v)
	})

	t.Run("Get non-string key", func(t *testing.T) {
		_, err := env.Get(value.Number(1))
		assert.ErrorIs(t, err, value.ErrInvalidKey)
	})

	t.Run("Keys", func(t *testing.T) {
		keys := slices.Collect(env.Keys())
		assert.Equal(t, []value.Value{value.String("foo"), value.String("num")}, keys)
	})

	t.Run("Values", func(t *testing.T) {
		vals := slices.Collect(env.Values())
		assert.Equal(t, []value.Value{value.String("bar"), value.Number(42)}, vals)
	})

	t.Run("All", func(t *testing.T) {
		var keys []value.Value
		var vals []value.Value
		for k, v := range env.All() {
			keys = append(keys, k)
			vals = append(vals, v)
		}
		assert.Equal(t, []value.Value{value.String("foo"), value.String("num")}, keys)
		assert.Equal(t, []value.Value{value.String("bar"), value.Number(42)}, vals)
	})

	t.Run("WithMarks", func(t *testing.T) {
		marked := env.WithMarks(1)
		v, err := marked.Attr("foo")
		require.NoError(t, err)
		assert.True(t, v.HasMarks(1))

		// same marks returns same instance
		assert.Equal(t, marked, marked.WithMarks(1))
	})
}

func TestFuncs(t *testing.T) {
	now := nowFunc
	t.Cleanup(func() {
		nowFunc = now
	})

	pretend, _ := time.Parse(time.RFC3339, "2021-01-01T00:00:00.020010Z")
	nowFunc = func() time.Time {
		pretend = pretend.Add(time.Hour)
		return pretend.UTC()
	}

	tests := []struct {
		in  string
		out string
		err string
	}{
		{in: "str()", err: "str: expected at least 1 arguments, got 0"},
		{in: "str('str')", out: "str"},
		{in: "str(1)", out: "1"},
		{in: "str(false)", out: "false"},
		{in: "str({'a':'b'})", out: `{"a": "b"}`},

		{in: "num()", err: "num: expected at least 1 arguments, got 0"},
		{in: "num('str')", err: "num: invalid number"},
		{in: "num(1)", out: "1"},
		{in: "num('100')", out: "100"},
		{in: "num('100.123')", out: "100.123"},
		{in: "num(false)", err: "num: invalid number"},
		{in: "num({'a':'b'})", err: "num: invalid number"},

		{in: "bool()", err: "bool: expected at least 1 arguments, got 0"},
		{in: "bool(1, 2)", err: "bool: expected at most 1 arguments, got 2"},
		{in: "bool(1)", out: "true"},
		{in: "bool(-1)", out: "true"},
		{in: "bool('')", out: "false"},
		{in: "bool('foo')", out: "true"},
		{in: "bool({})", out: "false"},
		{in: "bool({f:'oo'})", out: "true"},

		{in: "min(5, 4, 2)", out: "2"},
		{in: "min(5)", out: "5"},
		{in: "min('goo', 'foo')", out: "foo"},
		{in: "min()", out: "<null>"},
		{in: "min(5, 'foo')", err: "min: invalid kind: values passed to min must be the same kind"},

		{in: "now()", out: "2021-01-01T01:00:00Z"},
		{in: "now('2006-01-02')", out: "2021-01-01"},
		{in: "now('2006-01-02', false)", err: "now: expected at most 1 arguments, got 2"},
		{in: "now(false)", err: "now: argument format expects type string, got bool"},

		{in: "truncate()", err: "truncate: expected at least 2 arguments, got 0"},
		{in: "truncate('foo', 0, 2)", out: "fo"},
		{in: "truncate('foo', 0, 0)", out: ""},
		{in: "truncate('foo', 1, 0)", out: ""},
		{in: "truncate('foo', 1, 1000)", out: "oo"},
		{in: "truncate('foo', -1000, 1000)", out: "foo"},
		{in: "truncate('foo', 1000, 1000)", out: ""},
		{in: "truncate('foo', 0)", out: "foo"},
		{in: "truncate(123, 0)", err: "truncate: argument val expects type string, got number"},
		{in: "truncate(false, 0)", err: "truncate: argument val expects type string, got bool"},
		{in: "truncate('bar', 0, 3, false)", err: "truncate: expected at most 3 arguments, got 4"},

		{in: "base64_encode('hello')", out: "aGVsbG8="},
		{in: "base64_decode('aGVsbG8=')", out: "hello"},
		{in: "base64_decode('aGVsbG')", err: "base64_decode: illegal base64 data at input byte 4"},
	}

	env := NewEnv()
	env.RegisterFunction(append(Functions(), testFuncs...)...)

	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			tree, err := parser.New(tc.in).Parse()
			require.NoError(t, err)

			val, err := eval.Eval(tree, env.Value())
			if tc.err != "" {
				require.ErrorContains(t, err, tc.err)
			} else {
				require.NoError(t, err)
				require.Equal(t, tc.out, val.String())
			}
		})
	}
}
