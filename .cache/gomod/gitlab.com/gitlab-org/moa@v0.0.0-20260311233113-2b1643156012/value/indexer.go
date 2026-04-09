package value

import (
	"fmt"
	"iter"
)

// Indexer is an interface used to represent array types.
type Indexer interface {
	Get(Value) (Value, error)
	Values() iter.Seq[Value]
	Len() int

	Index(int) (Value, error)
	All() iter.Seq2[int, Value]
	WithMarks(marks uint16) Indexer
}

// NewList returns a new array value backed by List.
func NewList(v ...Value) Value {
	return Array(&List{v: v})
}

// List implements Indexer and is the default for the array type.
type List struct {
	v     []Value
	marks uint16
}

// Index returns the array's value at the specified index (int).
func (l *List) Index(i int) (Value, error) {
	if i < 0 || i >= len(l.v) {
		return null, ErrArrayIndexOutOfRange
	}

	return l.v[i].WithMarks(l.marks), nil
}

// Get returns the array's value at the specified index (Value).
func (l *List) Get(key Value) (Value, error) {
	if key.kind != NumberKind {
		return null, fmt.Errorf("%w: array requires number key not %v", ErrInvalidKey, key.kind)
	}

	idx := int(key.v.(float64))
	if float64(idx) != key.v.(float64) {
		return null, fmt.Errorf("%w: %v cannot be represented as integer", ErrInvalidKey, key.v)
	}

	return l.Index(idx)
}

// All returns the array's (idx, Value) pairs.
func (l *List) All() iter.Seq2[int, Value] {
	return func(yield func(int, Value) bool) {
		for idx, v := range l.v {
			if !yield(idx, v.WithMarks(l.marks)) {
				return
			}
		}
	}
}

// Values returns the array's values.
func (l *List) Values() iter.Seq[Value] {
	return func(yield func(Value) bool) {
		for _, v := range l.v {
			if !yield(v.WithMarks(l.marks)) {
				return
			}
		}
	}
}

// Len returns the array's length.
func (l *List) Len() int {
	return len(l.v)
}

// WithMarks returns a new Indexer with the additional marks added.
func (l *List) WithMarks(marks uint16) Indexer {
	if l.marks&marks == marks {
		return l
	}

	return &List{v: l.v, marks: l.marks | marks}
}
