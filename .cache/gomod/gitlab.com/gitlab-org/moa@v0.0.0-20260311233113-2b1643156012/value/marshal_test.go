package value

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMarshalJSON(t *testing.T) {
	notOne, _ := Number(1).Negate()
	obj := MustMap(
		String("i got"), Number(99),
		String("problems"), String("but an"),
		String("array"), NewList(notOne, NewList(), MustMap(), Null(), Func(nil), Bool(true), Bool(false)),
		String("simple"), NewList(Number(1), Number(2)),
	)

	data, err := json.Marshal(obj)
	require.NoError(t, err)
	assert.Equal(t, `{"i got":99,"problems":"but an","array":[-1,[],{},null,"\u003cfunc\u003e",true,false],"simple":[1,2]}`, string(data))
}

func TestUnmarshal(t *testing.T) {
	tests := []struct {
		in  string
		out Value
		err string
	}{
		{`null`, Null(), ""},
		{`true`, Bool(true), ""},
		{`false`, Bool(false), ""},
		{`123`, Number(123), ""},
		{`123.123`, Number(123.123), ""},
		{`"foobar"`, String("foobar"), ""},
		{`[null,true,false,123,123.123,"foobar",[1],{"foo":"bar"}]`, NewList(Null(), Bool(true), Bool(false), Number(123), Number(123.123), String("foobar"), NewList(Number(1)), MustMap(String("foo"), String("bar"))), ""},
		{`{"foo":"bar","arr":[1,"2"]}`, MustMap(String("foo"), String("bar"), String("arr"), NewList(Number(1), String("2"))), ""},
		{`"${{ 'foo'+'bar' }}"`, String("${{ 'foo'+'bar' }}"), ""},

		{`{"foo":"foo"+"bar","num":1.0+1.0}`, Null(), "invalid character '+' after object key:value pair"},
		{`{123: 123}`, Null(), "invalid character '1' looking for beginning of object key string"},
	}

	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			var v Value

			err := json.Unmarshal([]byte(tc.in), &v)
			if tc.err != "" {
				require.ErrorContains(t, err, tc.err)
			} else {
				require.NoError(t, err)
			}
			assert.True(t, Value(tc.out).Equal(v).Truthy())
		})
	}
}

func BenchmarkJSONUnmarshal(b *testing.B) {
	data := []byte(`{"name":"John","age":30,"city":"New York","active":true,"scores":[95,87,92],"metadata":{"created":"2023-01-01","updated":null}}`)

	for b.Loop() {
		var v Value
		require.NoError(b, json.Unmarshal(data, &v))
	}
}
