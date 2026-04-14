package value

import (
	"fmt"
	"iter"
)

// Mapper is an interface used to represent objects types.
type Mapper interface {
	Get(Value) (Value, error)
	Values() iter.Seq[Value]
	Len() int

	Attr(string) (Value, error)
	All() iter.Seq2[Value, Value]
	Keys() iter.Seq[Value]
	WithMarks(marks uint16) Mapper
}

// Map implements Mapper and is the default for the object type.
type Map struct {
	m     map[string]Value
	keys  []Value
	marks uint16
}

// MustMap creates a new ordered map by passing (key, value, key, value)
//
// This function panics if there's an odd number of elements passed, or
// if a key value is not a String.
func MustMap(kvs ...Value) Value {
	m, err := NewMap(kvs...)
	if err != nil {
		panic(err)
	}

	return m
}

// NewMap creates a new ordered map by passing (key, value, key, value)
func NewMap(kvs ...Value) (Value, error) {
	if len(kvs)%2 != 0 {
		return null, fmt.Errorf("mismatching keys and value element count")
	}

	keys := make([]Value, 0, len(kvs)/2)
	vals := make(map[string]Value, len(keys))

	for i := 0; i < len(kvs); i += 2 {
		if kvs[i].kind != StringKind {
			return null, fmt.Errorf("key was not of kind string")
		}

		key := kvs[i].v.(string)
		if _, ok := vals[key]; ok {
			vals[key] = kvs[i+1]
			continue
		}

		keys = append(keys, kvs[i])
		vals[key] = kvs[i+1]
	}

	return Object(&Map{m: vals, keys: keys}), nil
}

// Attr returns an object value by key (string).
func (m *Map) Attr(key string) (Value, error) {
	val, ok := m.m[key]
	if !ok {
		return null, ErrAttributeNotFound
	}

	return val.WithMarks(m.marks), nil
}

// Get returns an object value by key (Value).
func (m *Map) Get(key Value) (Value, error) {
	if key.kind != StringKind {
		return null, fmt.Errorf("%w: object requires string key not %v", ErrInvalidKey, key.kind)
	}

	return m.Attr(key.v.(string))
}

// All returns the object's key/value pairs.
func (m *Map) All() iter.Seq2[Value, Value] {
	return func(yield func(Value, Value) bool) {
		for _, key := range m.keys {
			if !yield(key.WithMarks(m.marks), m.m[key.v.(string)].WithMarks(m.marks)) {
				return
			}
		}
	}
}

// Values returns the object's values.
func (m *Map) Values() iter.Seq[Value] {
	return func(yield func(Value) bool) {
		for _, key := range m.keys {
			if !yield(m.m[key.v.(string)].WithMarks(m.marks)) {
				return
			}
		}
	}
}

// Keys returns the object's keys.
func (m *Map) Keys() iter.Seq[Value] {
	return func(yield func(Value) bool) {
		for _, v := range m.keys {
			if !yield(v.WithMarks(m.marks)) {
				return
			}
		}
	}
}

// Len returns the object's length.
func (m *Map) Len() int {
	return len(m.keys)
}

// WithMarks returns a new Mapper with the additional marks added.
func (m *Map) WithMarks(marks uint16) Mapper {
	if m.marks&marks == marks {
		return m
	}

	return &Map{m: m.m, keys: m.keys, marks: m.marks | marks}
}
