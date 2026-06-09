package value

import (
	"cmp"
	"fmt"
	"math"
	"slices"
)

// Negate negates the value.
//
// For boolean values: !value
// For number values:  -value
func (v Value) Negate() (Value, error) {
	switch v.kind {
	case BoolKind:
		return v.Not(), nil

	case NumberKind:
		return Value{kind: NumberKind, v: -v.v.(float64), marks: v.marks}, nil

	default:
		return null, ErrInvalidKind
	}
}

// Not returns true if the value is falsy.
func (v Value) Not() Value {
	return Value{kind: BoolKind, v: !v.Truthy(), marks: v.Marks(false)}
}

// LessThan returns true if v is less than other. Ordering is defined on
// same-kind bool, number, string, and array values (arrays recurse). Other
// kinds or operands of different kinds return an error.
func (v Value) LessThan(other Value) (Value, error) {
	c, err := v.orderCompare(other)
	if err != nil {
		return null, err
	}
	return Value{kind: BoolKind, v: c < 0, marks: v.Marks(false) | other.Marks(false)}, nil
}

// LessThanEqual returns true if v is less than or equal to other. See
// [Value.LessThan] for the orderable rules.
func (v Value) LessThanEqual(other Value) (Value, error) {
	c, err := v.orderCompare(other)
	if err != nil {
		return null, err
	}
	return Value{kind: BoolKind, v: c <= 0, marks: v.Marks(false) | other.Marks(false)}, nil
}

// Equal returns true if the values are identical. Equality is defined on all
// kinds; values of different kinds are never equal.
func (v Value) Equal(other Value) Value {
	return Value{kind: BoolKind, v: v.compare(other) == 0, marks: v.Marks(false) | other.Marks(false)}
}

// GreaterThan returns true if v is greater than other. See [Value.LessThan]
// for the orderable rules.
func (v Value) GreaterThan(other Value) (Value, error) {
	c, err := v.orderCompare(other)
	if err != nil {
		return null, err
	}
	return Value{kind: BoolKind, v: c > 0, marks: v.Marks(false) | other.Marks(false)}, nil
}

// GreaterThanEqual returns true if v is greater than or equal to other. See
// [Value.LessThan] for the orderable rules.
func (v Value) GreaterThanEqual(other Value) (Value, error) {
	c, err := v.orderCompare(other)
	if err != nil {
		return null, err
	}
	return Value{kind: BoolKind, v: c >= 0, marks: v.Marks(false) | other.Marks(false)}, nil
}

// orderCompare returns -1/0/1 for orderable pairs and an error otherwise.
// It enforces the language-level ordering rules: operands must share a kind,
// and the kind must be bool, number, string, or array. Array elements are
// compared recursively under the same rules.
func (v Value) orderCompare(other Value) (int, error) {
	if v.kind != other.kind {
		return 0, fmt.Errorf("%w: cannot order %v and %v", ErrInvalidKind, v.kind, other.kind)
	}

	switch v.kind {
	case BoolKind:
		a, b := v.v.(bool), other.v.(bool)
		switch {
		case a == b:
			return 0, nil
		case !a && b:
			return -1, nil
		default:
			return 1, nil
		}

	case NumberKind:
		return cmp.Compare(v.v.(float64), other.v.(float64)), nil

	case StringKind:
		return cmp.Compare(v.v.(string), other.v.(string)), nil
	case ArrayKind:
		lhs, rhs := v.v.(Indexer), other.v.(Indexer)
		n := min(lhs.Len(), rhs.Len())
		for i := range n {
			li, _ := lhs.Index(i)
			ri, _ := rhs.Index(i)
			c, err := li.orderCompare(ri)
			if err != nil {
				return 0, fmt.Errorf("at index %d: %w", i, err)
			}
			if c != 0 {
				return c, nil
			}
		}
		return cmp.Compare(lhs.Len(), rhs.Len()), nil

	default:
		return 0, fmt.Errorf("%w: cannot order %v values", ErrInvalidKind, v.kind)
	}
}

func (v Value) compare(other Value) int {
	if v.kind != other.kind {
		return cmp.Compare(v.kind, other.kind)
	}

	switch v.kind {
	case StringKind:
		return cmp.Compare(v.v.(string), other.v.(string))

	case NumberKind:
		return cmp.Compare(v.v.(float64), other.v.(float64))

	case BoolKind:
		a, b := v.v.(bool), other.v.(bool)
		switch {
		case a == b:
			return 0
		case !a && b:
			return -1
		default:
			return 1
		}

	case ObjectKind:
		m1 := v.v.(Mapper)
		m2 := other.v.(Mapper)

		// compare by length
		if m1.Len() != m2.Len() {
			return cmp.Compare(m1.Len(), m2.Len())
		}

		// compare by keys
		// we sort them by value, rather than their natural insertion order, so that
		// the ordered of an ordered map is irrelevant for comparisons.
		keys1 := slices.Collect(m1.Keys())
		keys2 := slices.Collect(m2.Keys())
		slices.SortFunc(keys1, Value.compare)
		slices.SortFunc(keys2, Value.compare)

		keyCmp := slices.CompareFunc(keys1, keys2, Value.compare)
		if keyCmp != 0 {
			return keyCmp
		}

		// compare by values
		for _, k := range keys1 {
			v1, _ := m1.Get(k)
			v2, _ := m2.Get(k)
			if cmp := v1.compare(v2); cmp != 0 {
				return cmp
			}
		}

		return 0

	case ArrayKind:
		return slices.CompareFunc(slices.Collect(v.v.(Indexer).Values()), slices.Collect(other.v.(Indexer).Values()), Value.compare)

	case NullKind:
		return 0

	case FuncKind:
		return cmp.Compare(v.v.(*funcValue).id, other.v.(*funcValue).id)

	default:
		panic("unknown value type (compare)")
	}
}

// Add adds x and returns a new value with the result.
func (v Value) Add(x Value) (Value, error) {
	switch {
	case v.kind == NumberKind && x.kind == NumberKind:
		return Value{
			kind:  NumberKind,
			v:     v.v.(float64) + x.v.(float64),
			marks: v.marks | x.marks,
		}, nil

	case v.kind == StringKind && x.kind == StringKind:
		return Value{kind: StringKind, v: v.v.(string) + x.v.(string), marks: v.marks | x.marks}, nil

	default:
		return null, fmt.Errorf("%w: %v + %v unsupported", ErrInvalidKind, v.kind, x.kind)
	}
}

// Subtract subtracts x and returns a new value with the result.
func (v Value) Subtract(x Value) (Value, error) {
	if v.kind != NumberKind || x.kind != NumberKind {
		return null, fmt.Errorf("%w: %v - %v unsupported", ErrInvalidKind, v.kind, x.kind)
	}

	return Value{
		kind:  NumberKind,
		v:     v.v.(float64) - x.v.(float64),
		marks: v.marks | x.marks,
	}, nil
}

// Multiply multiplies by x and returns a new value with the result.
func (v Value) Multiply(x Value) (Value, error) {
	if v.kind != NumberKind || x.kind != NumberKind {
		return null, fmt.Errorf("%w: %v * %v unsupported", ErrInvalidKind, v.kind, x.kind)
	}

	return Value{
		kind:  NumberKind,
		v:     v.v.(float64) * x.v.(float64),
		marks: v.marks | x.marks,
	}, nil
}

// Divide divides by x and returns a new value with the result.
func (v Value) Divide(x Value) (Value, error) {
	if v.kind != NumberKind || x.kind != NumberKind {
		return null, fmt.Errorf("%w: %v / %v unsupported", ErrInvalidKind, v.kind, x.kind)
	}

	if x.v.(float64) == 0 {
		return null, ErrDivisionByZero
	}

	return Value{
		kind:  NumberKind,
		v:     v.v.(float64) / x.v.(float64),
		marks: v.marks | x.marks,
	}, nil
}

// Modulo calculates v % x and returns a new value with the result.
func (v Value) Modulo(x Value) (Value, error) {
	if v.kind != NumberKind || x.kind != NumberKind {
		return null, fmt.Errorf("%w: %v %% %v unsupported", ErrInvalidKind, v.kind, x.kind)
	}

	if x.v.(float64) == 0 {
		return null, ErrDivisionByZero
	}

	return Value{
		kind:  NumberKind,
		v:     math.Mod(v.v.(float64), x.v.(float64)),
		marks: v.marks | x.marks,
	}, nil
}

// Call calls the function value with the specified arguments.
func (v Value) Call(args ...Value) (Value, error) {
	if v.kind != FuncKind {
		return null, fmt.Errorf("%w: cannot call on type %v", ErrInvalidKind, v.kind)
	}

	fv := v.v.(*funcValue)
	if fv.fn == nil {
		return null, fmt.Errorf("nil function")
	}

	return fv.fn(args...)
}
