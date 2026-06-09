package value

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestKindName(t *testing.T) {
	tests := map[string]Kind{
		"null":   NullKind,
		"bool":   BoolKind,
		"number": NumberKind,
		"string": StringKind,
		"array":  ArrayKind,
		"object": ObjectKind,
		"func":   FuncKind,
	}

	for name, val := range tests {
		assert.Equal(t, name, fmt.Sprintf("%v", val))
	}

	require.Panics(t, func() {
		_ = Kind(128).String()
	})
}

func TestNils(t *testing.T) {
	require.NotPanics(t, func() {
		Func(nil).Call(Null())
		l := NewList()
		l.Len()
		indexer, _ := l.Indexer()
		indexer.Len()
		indexer.Values()
		m, _ := NewMap()
		m.Len()
		mapper, _ := m.Mapper()
		mapper.Len()
		mapper.Values()
	})
}

func TestMarks(t *testing.T) {
	const (
		sensitiveMark = 1 << iota
		anotherMark
		unknownMark
	)

	v := String("I'm a sensitive value!").WithMarks(sensitiveMark)
	assert.True(t, v.HasMarks(sensitiveMark))

	modified := v.WithMarks(anotherMark)
	assert.True(t, modified.HasMarks(sensitiveMark))
	assert.True(t, modified.HasMarks(anotherMark))
	assert.False(t, modified.HasMarks(unknownMark))

	duped := modified.WithMarks(sensitiveMark)
	assert.True(t, duped.HasMarks(sensitiveMark|anotherMark))
	assert.False(t, duped.HasMarks(unknownMark))

	obj := MustMap(String("a"), MustMap(String("b"), String("c").WithMarks(anotherMark))).WithMarks(sensitiveMark)
	item, err := obj.Attr("a")
	require.NoError(t, err)
	assert.True(t, item.HasMarks(sensitiveMark))
	assert.Equal(t, uint16(sensitiveMark), obj.Marks(false))
	assert.Equal(t, uint16(sensitiveMark|anotherMark), obj.Marks(true))

	arr := NewList(String("a"), String("b")).WithMarks(sensitiveMark)
	item, err = arr.Index(1)
	require.NoError(t, err)
	assert.True(t, item.HasMarks(sensitiveMark))
}

func TestMapper(t *testing.T) {
	obj, err := NewMap(
		String("hello"), String("world"),
		String("foo"), String("bar"),
	)
	require.NoError(t, err)

	mapper, err := obj.Mapper()
	require.NoError(t, err)

	expected := []string{"hello", "world", "foo", "bar"}
	idx := 0
	for key, val := range mapper.All() {
		assert.Equal(t, expected[idx], key.String())
		assert.Equal(t, expected[idx+1], val.String())
		idx += 2
	}

	num := Number(10)
	mapper, err = num.Mapper()
	require.ErrorIs(t, err, ErrInvalidKind)
	assert.Nil(t, mapper)
}

func TestArrayAll(t *testing.T) {
	arr := NewList(
		String("hello"), String("world"),
		String("foo"), String("bar"),
	)

	indexer, err := arr.Indexer()
	require.NoError(t, err)

	expected := []string{"hello", "world", "foo", "bar"}
	idx := 0
	for key, val := range indexer.All() {
		assert.Equal(t, idx, key)
		assert.Equal(t, expected[idx], val.String())
		idx++
	}

	num := Number(10)
	indexer, err = num.Indexer()
	require.ErrorIs(t, err, ErrInvalidKind)
	assert.Nil(t, indexer)
}

func TestFloat(t *testing.T) {
	num := Number(1.99)
	f, err := num.Float()
	require.NoError(t, err)
	assert.Equal(t, 1.99, f)

	str := String("1.99")
	f, err = str.Float()
	require.ErrorIs(t, err, ErrInvalidKind)
	assert.Zero(t, f)
}

func TestInt64(t *testing.T) {
	num := Number(1.99)
	f, err := num.Int64()
	require.NoError(t, err)
	assert.Equal(t, int64(1), f)

	str := String("1.99")
	f, err = str.Int64()
	require.ErrorIs(t, err, ErrInvalidKind)
	assert.Zero(t, f)
}

func TestBool(t *testing.T) {
	b, err := Bool(true).Bool()
	require.NoError(t, err)
	assert.Equal(t, true, b)

	b, err = Bool(false).Bool()
	require.NoError(t, err)
	assert.Equal(t, false, b)
}

func TestTruthy(t *testing.T) {
	equality := []Value{
		String("x"),
		Number(1.0),
		Number(1),
		Number(-1.0),
		Number(-1),
		MustMap(String(""), Null()),
		NewList(Null()),
		Bool(true),
		Func(func(v ...Value) (Value, error) { return null, nil }),
		Func(nil),
	}

	for idx, equal := range equality {
		assert.True(t, equal.Truthy(), idx)
		assert.False(t, equal.Not().Truthy(), idx)
	}

	inequality := []Value{
		String(""),
		Number(0),
		MustMap(),
		NewList(),
		Bool(false),
		Null(),
		{},
	}

	for idx, equal := range inequality {
		assert.False(t, equal.Truthy(), idx)
		assert.True(t, equal.Not().Truthy(), idx)
	}
}

func TestLen(t *testing.T) {
	valid := []struct {
		val    Value
		length int
	}{
		{String("foobar"), 6},
		{NewList(), 0},
		{MustMap(), 0},
		{NewList(Bool(false), Null()), 2},
		{MustMap(String("foo"), NewList(Null(), Null())), 1},
	}

	for _, tc := range valid {
		length, err := tc.val.Len()
		assert.NoError(t, err)
		assert.Equal(t, tc.length, length)
	}

	invalid := []Value{
		Number(1234),
		Bool(false),
		Bool(true),
		Null(),
		Func(nil),
	}

	for _, val := range invalid {
		length, err := val.Len()
		assert.ErrorIs(t, err, ErrInvalidKind)
		assert.Equal(t, 0, length)
	}
}

func TestString(t *testing.T) {
	assert.Equal(t, "foobar", String("foobar").String())
	assert.Equal(t, "<null>", Null().String())
	assert.Equal(t, `{"foo": "bar", "bool": true}`, MustMap(String("foo"), String("bar"), String("bool"), Bool(true)).String())
	assert.Equal(t, `["string", true]`, NewList(String("string"), Bool(true)).String())
	assert.Equal(t, "1.4", Number(1.4).String())
	assert.Equal(t, "9000", Number(9000).String())
	assert.Equal(t, "<func>", Func(nil).String())
}

func TestFuncComparison(t *testing.T) {
	noop := func(...Value) (Value, error) { return Null(), nil }

	// Construction order determines ordering.
	f1 := Func(noop)
	f2 := Func(noop)

	// Same func is equal to itself.
	assert.True(t, f1.Equal(f1).Truthy())

	// Different funcs are not equal, even with same underlying function.
	assert.False(t, f1.Equal(f2).Truthy())

	// Language-level ordering is not defined for funcs.
	_, err := f1.LessThan(f2)
	assert.ErrorIs(t, err, ErrInvalidKind)

	// The value-layer total order still sorts funcs deterministically by
	// construction order, and after all other kinds.
	assert.Equal(t, -1, f1.compare(f2))
	assert.Equal(t, 1, f2.compare(f1))
	assert.Equal(t, -1, String("z").compare(f1))
	assert.Equal(t, -1, Number(999).compare(f1))
	assert.Equal(t, -1, Bool(true).compare(f1))
}

func TestObjectGetAttrIndex(t *testing.T) {
	obj := MustMap(
		String("foo"), String("bar"),
		String("bool"), Bool(true),
	)
	arr := NewList(Bool(true), Bool(false))
	str := String("foobar")

	tests := map[string]func(t *testing.T){
		"attr valid key": func(t *testing.T) {
			v, err := obj.Attr("foo")
			assert.NoError(t, err)
			assert.True(t, String("bar").Equal(v).Truthy())
		},
		"attr unknown key": func(t *testing.T) {
			v, err := obj.Attr("unknown")
			assert.ErrorIs(t, err, ErrAttributeNotFound)
			assert.Equal(t, Null(), v)
		},
		"attr invalid kind": func(t *testing.T) {
			v, err := arr.Attr("foo")
			assert.ErrorIs(t, err, ErrInvalidKind)
			assert.Equal(t, Null(), v)
		},
		"get valid key": func(t *testing.T) {
			v, err := obj.Get(String("foo"))
			assert.NoError(t, err)
			assert.True(t, v.Equal(String("bar")).Truthy())
		},
		"get unknown key": func(t *testing.T) {
			v, err := obj.Get(String("nope"))
			assert.ErrorIs(t, err, ErrAttributeNotFound)
			assert.Equal(t, Null(), v)
		},
		"get invalid by int": func(t *testing.T) {
			v, err := obj.Get(Number(0))
			assert.ErrorIs(t, err, ErrInvalidKey)
			assert.Equal(t, Null(), v)
		},
		"index valid (array)": func(t *testing.T) {
			v, err := arr.Index(0)
			assert.NoError(t, err)
			assert.Equal(t, Bool(true), v)
		},
		"index valid (string)": func(t *testing.T) {
			v, err := str.Index(0)
			assert.NoError(t, err)
			assert.Equal(t, String("f"), v)
		},
		"get valid by int (string)": func(t *testing.T) {
			v, err := str.Get(Number(1))
			assert.NoError(t, err)
			assert.True(t, v.Equal(String("o")).Truthy())
		},
		"get valid by float calc (string)": func(t *testing.T) {
			calc, err := Number(0.1).Multiply(Number(10))
			require.NoError(t, err)
			v, err := str.Get(calc)
			assert.NoError(t, err)
			assert.True(t, v.Equal(String("o")).Truthy())
		},
		"get invalid by float (string)": func(t *testing.T) {
			v, err := str.Get(Number(0.1))
			assert.ErrorIs(t, err, ErrInvalidKey)
			assert.Equal(t, Null(), v)
		},
		"get invalid (string)": func(t *testing.T) {
			v, err := str.Get(String("1"))
			assert.ErrorIs(t, err, ErrInvalidKey)
			assert.Equal(t, Null(), v)
		},
		"index invalid (number)": func(t *testing.T) {
			v, err := arr.Index(3)
			assert.ErrorIs(t, err, ErrArrayIndexOutOfRange)
			assert.Equal(t, Null(), v)
		},
		"index invalid (string)": func(t *testing.T) {
			v, err := str.Index(10)
			assert.ErrorIs(t, err, ErrArrayIndexOutOfRange)
			assert.Equal(t, Null(), v)
		},
		"index invalid kind": func(t *testing.T) {
			v, err := obj.Index(0)
			assert.ErrorIs(t, err, ErrInvalidKind)
			assert.Equal(t, Null(), v)
		},
		"get valid by int": func(t *testing.T) {
			v, err := arr.Get(Number(0))
			assert.NoError(t, err)
			assert.True(t, v.Equal(Bool(true)).Truthy())
		},
		"get invalid by string": func(t *testing.T) {
			v, err := arr.Get(String("foo"))
			assert.ErrorIs(t, err, ErrInvalidKey)
			assert.Equal(t, Null(), v)
		},
		"get out-of-bounds by int": func(t *testing.T) {
			v, err := arr.Get(Number(2))
			assert.ErrorIs(t, err, ErrArrayIndexOutOfRange)
			assert.Equal(t, Null(), v)
		},
		"get valid by float": func(t *testing.T) {
			v, err := arr.Get(Number(0.0))
			assert.NoError(t, err)
			assert.True(t, v.Equal(Bool(true)).Truthy())
		},
		"get valid by float calc (array)": func(t *testing.T) {
			calc, err := Number(0.1).Add(Number(0.9))
			require.NoError(t, err)
			v, err := arr.Get(calc)
			assert.NoError(t, err)
			assert.True(t, v.Equal(Bool(false)).Truthy())
		},
		"get invalid by float (array)": func(t *testing.T) {
			v, err := arr.Get(Number(0.1))
			assert.Error(t, err, ErrInvalidKey)
			assert.Equal(t, Null(), v)
		},
		"get invalid kind": func(t *testing.T) {
			v, err := Number(5.5).Get(String("hello"))
			assert.ErrorIs(t, err, ErrInvalidKind)
			assert.True(t, v.Equal(Null()).Truthy())
		},
	}

	for tn, tc := range tests {
		t.Run(tn, tc)
	}
}
