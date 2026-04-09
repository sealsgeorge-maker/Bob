package stdlib

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gitlab.com/gitlab-org/moa/internal/eval"
	"gitlab.com/gitlab-org/moa/internal/parser"
)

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
