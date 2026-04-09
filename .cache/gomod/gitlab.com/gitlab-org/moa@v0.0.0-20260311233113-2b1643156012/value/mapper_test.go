package value

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMustMap(t *testing.T) {
	require.NotPanics(t, func() {
		MustMap(String("foo"), String("bar"))
	})

	require.Panics(t, func() {
		MustMap(Number(1), String("bar"))
	})

	require.Panics(t, func() {
		MustMap(String("foo"))
	})
}

func TestNewMap(t *testing.T) {
	_, err := NewMap(String("foo"), String("bar"))
	require.NoError(t, err)

	_, err = NewMap(Number(1), String("bar"))
	require.Error(t, err)

	_, err = NewMap(String("foo"))
	require.Error(t, err)
}

func TestOrderedMap(t *testing.T) {
	m, err := NewMap(
		String("one"), String("bar"),
		String("999"), Number(999),
		String("xyz"), String("foo"),
		String("one"), String("foo"), // dupe
		String("xxx"), String("xxx"),
		String("eee"), Number(123),
	)
	require.NoError(t, err)

	length, err := m.Len()
	require.NoError(t, err)
	assert.Equal(t, 5, length)

	assert.Equal(t, `{"one": "foo", "999": 999, "xyz": "foo", "xxx": "xxx", "eee": 123}`, m.String())
}
