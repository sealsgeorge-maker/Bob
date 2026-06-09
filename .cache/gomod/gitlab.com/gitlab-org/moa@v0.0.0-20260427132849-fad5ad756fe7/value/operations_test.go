package value

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNegate(t *testing.T) {
	negateFalse, err := Bool(false).Negate()
	require.NoError(t, err)
	assert.True(t, negateFalse.Truthy())

	negateTrue, err := Bool(true).Negate()
	require.NoError(t, err)
	assert.False(t, negateTrue.Truthy())

	negatePositiveNumber, err := Number(1).Negate()
	require.NoError(t, err)
	assert.Equal(t, Number(-1), negatePositiveNumber)

	negateNegativeNumber, err := Number(-1).Negate()
	require.NoError(t, err)
	assert.True(t, negateNegativeNumber.Truthy())

	_, err = String("1").Negate()
	require.ErrorIs(t, err, ErrInvalidKind)
}

func TestLessThan(t *testing.T) {
	mustLess := func(a, b Value) bool {
		t.Helper()
		r, err := a.LessThan(b)
		require.NoError(t, err)
		return r.Truthy()
	}

	assert.False(t, mustLess(Number(1), Number(1)))
	assert.True(t, mustLess(Number(0), Number(1)))
	assert.False(t, mustLess(Number(1), Number(0)))
	assert.True(t, mustLess(String("a"), String("b")))
	assert.True(t, mustLess(Bool(false), Bool(true)))
	assert.True(t, mustLess(NewList(Number(1), Number(2)), NewList(Number(1), Number(3))))
	assert.True(t, mustLess(NewList(Number(1)), NewList(Number(1), Number(2))))
}

func TestLessThanEqual(t *testing.T) {
	mustLessEq := func(a, b Value) bool {
		t.Helper()
		r, err := a.LessThanEqual(b)
		require.NoError(t, err)
		return r.Truthy()
	}

	assert.True(t, mustLessEq(Number(1), Number(1)))
	assert.True(t, mustLessEq(Number(0), Number(1)))
	assert.False(t, mustLessEq(Number(1), Number(0)))
}

func TestEqual(t *testing.T) {
	assert.True(t, Number(1).Equal(Number(1)).Truthy())
	assert.False(t, Number(0).Equal(Number(1)).Truthy())
	assert.False(t, Number(1).Equal(Number(0)).Truthy())

	// Equality is defined across kinds — different kinds are never equal.
	assert.False(t, Number(1).Equal(String("1")).Truthy())
	assert.False(t, Null().Equal(Bool(false)).Truthy())
}

func TestGreaterThan(t *testing.T) {
	mustGreater := func(a, b Value) bool {
		t.Helper()
		r, err := a.GreaterThan(b)
		require.NoError(t, err)
		return r.Truthy()
	}

	assert.False(t, mustGreater(Number(1), Number(1)))
	assert.False(t, mustGreater(Number(0), Number(1)))
	assert.True(t, mustGreater(Number(1), Number(0)))
}

func TestGreaterThanEqual(t *testing.T) {
	mustGreaterEq := func(a, b Value) bool {
		t.Helper()
		r, err := a.GreaterThanEqual(b)
		require.NoError(t, err)
		return r.Truthy()
	}

	assert.True(t, mustGreaterEq(Number(1), Number(1)))
	assert.False(t, mustGreaterEq(Number(0), Number(1)))
	assert.True(t, mustGreaterEq(Number(1), Number(0)))
}

func TestOrderingErrors(t *testing.T) {
	noop := func(v ...Value) (Value, error) { return Null(), nil }

	cases := []struct {
		name string
		lhs  Value
		rhs  Value
	}{
		{"cross-type scalar", String("5"), Number(10)},
		{"null operand", Null(), Null()},
		{"object operand", MustMap(String("a"), Number(1)), MustMap(String("a"), Number(2))},
		{"func operand", Func(noop), Func(noop)},
		{"array with cross-type element", NewList(Number(1), String("a")), NewList(Number(1), Number(2))},
		{"array with object element", NewList(MustMap(String("a"), Number(1))), NewList(MustMap(String("a"), Number(2)))},
		{"array with null element", NewList(Null()), NewList(Null())},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.lhs.LessThan(tc.rhs)
			assert.ErrorIs(t, err, ErrInvalidKind)

			_, err = tc.lhs.LessThanEqual(tc.rhs)
			assert.ErrorIs(t, err, ErrInvalidKind)

			_, err = tc.lhs.GreaterThan(tc.rhs)
			assert.ErrorIs(t, err, ErrInvalidKind)

			_, err = tc.lhs.GreaterThanEqual(tc.rhs)
			assert.ErrorIs(t, err, ErrInvalidKind)
		})
	}
}

func TestCompare(t *testing.T) {
	tests := []struct {
		v1, v2 Value
		result any
	}{
		// type order
		{Null(), Bool(false), -1},
		{Null(), Bool(true), -1},
		{Bool(false), Number(0), -1},
		{Bool(true), Number(0), -1},
		{Number(0), String(""), -1},
		{Number(0), String("abc"), -1},
		{String(""), NewList(Null()), -1},
		{String(""), NewList(Number(1)), -1},
		{NewList(Null()), MustMap(String(""), Null()), -1},
		{NewList(Number(1)), MustMap(String("abc"), Number(1)), -1},

		// string
		{String("a"), String("b"), -1},
		{String("a"), String("a"), 0},
		{String("b"), String("a"), 1},

		// integer
		{Number(0), Number(1), -1},
		{Number(1), Number(1), 0},
		{Number(1), Number(0), 1},

		// float
		{Number(0.0), Number(1.0), -1},
		{Number(1.0), Number(1.0), 0},
		{Number(1.0), Number(0.0), 1},

		// mixed int/float
		{Number(0), Number(1.0), -1},
		{Number(1.0), Number(1), 0},
		{Number(1.0), Number(0), 1},

		// bool
		{Bool(false), Bool(true), -1},
		{Bool(true), Bool(true), 0},
		{Bool(true), Bool(false), 1},

		// empty objects
		{MustMap(), MustMap(), 0},
		{MustMap(), MustMap(String("a"), Null()), -1},
		{MustMap(String("a"), Null()), MustMap(), 1},

		// object length
		{MustMap(String("a"), Null()), MustMap(String(""), Null(), String("b"), Null()), -1},
		{MustMap(String(""), Null(), String("b"), Null()), MustMap(String("a"), Null()), 1},

		// object keys
		{MustMap(String("a"), Null()), MustMap(String("b"), Null()), -1},
		{MustMap(String("a"), Null()), MustMap(String("a"), Null()), 0},
		{MustMap(String("b"), Null()), MustMap(String("a"), Null()), 1},
		{MustMap(String("a"), String("bar"), String("b"), Null()), MustMap(String("b"), Null(), String("a"), String("foo")), -1},
		{MustMap(String("a"), String("foo"), String("b"), Null()), MustMap(String("b"), Null(), String("a"), String("foo")), 0},
		{MustMap(String("a"), String("foo"), String("b"), Null()), MustMap(String("b"), Null(), String("a"), String("bar")), 1},
		{MustMap(String("a"), Number(1)), MustMap(String("a"), Number(1), String("b"), Number(2)), -1},
		{MustMap(String("a"), Number(1), String("b"), Number(2)), MustMap(String("a"), Number(1), String("b"), Number(2)), 0},
		{MustMap(String("a"), Number(1), String("b"), Number(2)), MustMap(String("a"), Number(1)), 1},
		{MustMap(String("a"), Number(1), String("b"), Number(2), String("c"), Number(3)), MustMap(String("a"), Number(1), String("b"), Number(3), String("c"), Number(3)), -1},
		{MustMap(String("a"), Number(1), String("b"), Number(3), String("c"), Number(3)), MustMap(String("a"), Number(1), String("b"), Number(2), String("c"), Number(3)), 1},

		// object values
		{MustMap(String("a"), Number(0)), MustMap(String("a"), Number(1)), -1},
		{MustMap(String("a"), Number(1)), MustMap(String("a"), Number(1)), 0},
		{MustMap(String("a"), Number(1)), MustMap(String("a"), Number(0)), 1},

		// object nested
		{MustMap(String("a"), MustMap(String("x"), Number(1))), MustMap(String("a"), MustMap(String("x"), Number(2))), -1},
		{MustMap(String("a"), MustMap(String("x"), Number(1))), MustMap(String("a"), MustMap(String("x"), Number(1))), 0},
		{MustMap(String("a"), MustMap(String("x"), Number(2))), MustMap(String("a"), MustMap(String("x"), Number(1))), 1},

		// array length
		{NewList(Null()), NewList(Null(), Null()), -1},
		{NewList(Null(), Null()), NewList(Null()), 1},

		// array values
		{NewList(Number(0)), NewList(Number(1)), -1},
		{NewList(Number(1)), NewList(Number(1)), 0},
		{NewList(Number(1)), NewList(Number(0)), 1},

		// null values
		{Value{}, Value{}, 0},
		{Null(), Null(), 0},
	}

	for _, tc := range tests {
		assert.Equal(t, tc.result, tc.v1.compare(tc.v2), "compare(%v, %v)", tc.v1, tc.v2)
	}
}

func TestAdd(t *testing.T) {
	addString, err := String("foo").Add(String("bar"))
	require.NoError(t, err)
	assert.Equal(t, "foobar", addString.String())

	addNumber, err := Number(1).Add(Number(5))
	require.NoError(t, err)
	assert.True(t, addNumber.Equal(Number(6)).Truthy())

	_, err = Bool(true).Add(Bool(true))
	require.ErrorIs(t, err, ErrInvalidKind)
}

func TestSubtract(t *testing.T) {
	subtractNumber, err := Number(5).Subtract(Number(1))
	require.NoError(t, err)
	assert.True(t, subtractNumber.Equal(Number(4)).Truthy())

	_, err = Bool(true).Subtract(Bool(true))
	require.ErrorIs(t, err, ErrInvalidKind)
}

func TestMultiply(t *testing.T) {
	subtractNumber, err := Number(1).Multiply(Number(100))
	require.NoError(t, err)
	assert.True(t, subtractNumber.Equal(Number(100)).Truthy())

	_, err = Bool(true).Multiply(Bool(true))
	require.ErrorIs(t, err, ErrInvalidKind)
}

func TestDivide(t *testing.T) {
	divideNumber, err := Number(100).Divide(Number(1))
	require.NoError(t, err)
	assert.True(t, divideNumber.Equal(Number(100)).Truthy())

	divideNumberZero, err := Number(100).Divide(Number(0))
	require.ErrorIs(t, err, ErrDivisionByZero)
	assert.True(t, divideNumberZero.Equal(Null()).Truthy())

	_, err = Bool(true).Divide(Bool(true))
	require.ErrorIs(t, err, ErrInvalidKind)
}

func TestModulo(t *testing.T) {
	moduloNumber, err := Number(5).Modulo(Number(3))
	require.NoError(t, err)
	assert.True(t, moduloNumber.Equal(Number(2)).Truthy())

	moduloNumberZero, err := Number(5).Modulo(Number(0))
	require.ErrorIs(t, err, ErrDivisionByZero)
	assert.True(t, moduloNumberZero.Equal(Null()).Truthy())

	_, err = Bool(true).Modulo(Bool(true))
	require.ErrorIs(t, err, ErrInvalidKind)
}

func TestCall(t *testing.T) {
	fn := Func(func(v ...Value) (Value, error) {
		return Number(len(v)), assert.AnError
	})

	oneArg, err := fn.Call(String("foo"))
	assert.ErrorIs(t, err, assert.AnError)
	assert.True(t, oneArg.Equal(Number(1)).Truthy())

	twoArg, err := fn.Call(String("foo"), String("bar"))
	assert.ErrorIs(t, err, assert.AnError)
	assert.True(t, twoArg.Equal(Number(2)).Truthy())

	_, err = Bool(true).Call(Bool(true))
	require.ErrorIs(t, err, ErrInvalidKind)
}
