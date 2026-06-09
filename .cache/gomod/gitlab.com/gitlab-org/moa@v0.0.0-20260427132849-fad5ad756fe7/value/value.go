package value

import (
	"errors"
	"fmt"
	"iter"
	"strconv"
	"sync/atomic"
	"unicode/utf8"
)

type (
	Kind     uint8
	Function = func(...Value) (Value, error)
)

// funcID is a global counter for function construction order.
var funcID atomic.Uint64

// funcValue wraps a function with a unique construction order ID.
type funcValue struct {
	fn Function
	id uint64
}

func (k Kind) String() string {
	switch k {
	case NullKind:
		return "null"
	case BoolKind:
		return "bool"
	case NumberKind:
		return "number"
	case StringKind:
		return "string"
	case ArrayKind:
		return "array"
	case ObjectKind:
		return "object"
	case FuncKind:
		return "func"
	default:
		panic("unknown kind")
	}
}

var (
	ErrInvalidKind          = errors.New("invalid kind")
	ErrAttributeNotFound    = errors.New("attribute not found")
	ErrArrayIndexOutOfRange = errors.New("array index out of range")
	ErrInvalidKey           = errors.New("invalid key")
	ErrDivisionByZero       = errors.New("division by zero")

	null = Value{}
)

const (
	NullKind Kind = iota
	BoolKind
	NumberKind
	StringKind
	ArrayKind
	ObjectKind
	FuncKind
)

// Value represents a value of the following types:
// string, number, bool, object, array, null, func
type Value struct {
	kind  Kind
	v     any
	marks uint16
}

// Kind returns the value's Kind
func (v Value) Kind() Kind {
	return v.kind
}

// String returns a new string value.
func String(v string) Value {
	return Value{kind: StringKind, v: v}
}

// Bool returns a new bool value.
func Bool(v bool) Value {
	return Value{kind: BoolKind, v: v}
}

// Number returns a new number value.
func Number[T ~int | ~int64 | ~uint64 | ~float64](v T) Value {
	switch v := any(v).(type) {
	case int:
		return Value{kind: NumberKind, v: float64(v)}
	case int64:
		return Value{kind: NumberKind, v: float64(v)}
	case uint64:
		return Value{kind: NumberKind, v: float64(v)}
	case float64:
		return Value{kind: NumberKind, v: v}
	}

	panic("unsupported number") // impossible
}

// Object returns a new object value.
func Object(v Mapper) Value {
	return Value{kind: ObjectKind, v: v}
}

// Array returns a new array value.
func Array(v Indexer) Value {
	return Value{kind: ArrayKind, v: v}
}

// Null returns null value.
func Null() Value {
	return null
}

// Func returns a new func value.
func Func(fn func(...Value) (Value, error)) Value {
	return Value{kind: FuncKind, v: &funcValue{fn: fn, id: funcID.Add(1)}}
}

// Marks returns the values marks.
func (v Value) Marks(recursive bool) uint16 {
	result := v.marks
	if !recursive {
		return result
	}

	var seq iter.Seq[Value]
	switch v.kind {
	case ObjectKind:
		seq = v.v.(Mapper).Values()
	case ArrayKind:
		seq = v.v.(Indexer).Values()
	}

	if seq == nil {
		return result
	}
	for val := range seq {
		result |= val.Marks(true)
	}

	return result
}

// HasMarks returns whether the value has the specified marks.
func (v Value) HasMarks(marks uint16) bool {
	return v.marks&marks == marks
}

// WithMarks returns a copy of the value with the specified marks.
//
// Marks are not considered part of the value for equality/comparison.
func (v Value) WithMarks(marks uint16) Value {
	if v.marks&marks == marks {
		return v
	}

	newVal := Value{kind: v.kind, v: v.v, marks: v.marks | marks}

	switch newVal.kind {
	case ObjectKind:
		newVal.v = v.v.(Mapper).WithMarks(marks)

	case ArrayKind:
		newVal.v = v.v.(Indexer).WithMarks(marks)
	}

	return newVal
}

// Attr returns an attributes value by name.
func (v Value) Attr(name string) (Value, error) {
	if v.kind != ObjectKind {
		return null, fmt.Errorf("%w: attribute access requires object not %v", ErrInvalidKind, v.kind)
	}

	return v.v.(Mapper).Attr(name)
}

// Index returns an array's value by index.
func (v Value) Index(i int) (Value, error) {
	switch v.kind {
	case ArrayKind:
		return v.v.(Indexer).Index(i)

	case StringKind:
		for idx, r := range v.v.(string) {
			if i == idx {
				return String(string(r)).WithMarks(v.marks), nil
			}
		}

		return null, ErrArrayIndexOutOfRange
	}

	return null, fmt.Errorf("%w: index access requires array not %v", ErrInvalidKind, v.kind)
}

// Get returns either an attribute or index value.
//
// The key can therefore be a number or string.
func (v Value) Get(key Value) (Value, error) {
	switch v.kind {
	case ObjectKind:
		return v.v.(Mapper).Get(key)

	case ArrayKind:
		return v.v.(Indexer).Get(key)

	case StringKind:
		if key.kind != NumberKind {
			return null, fmt.Errorf("%w: %v requires number key not %v", ErrInvalidKey, v.kind, key.kind)
		}

		idx := int(key.v.(float64))
		if float64(idx) != key.v.(float64) {
			return null, fmt.Errorf("%w: %v cannot be represented as integer", ErrInvalidKey, key.v)
		}

		return v.Index(idx)
	default:
		return null, fmt.Errorf("%w: attribute access works for object or array, not %v", ErrInvalidKind, v.kind)
	}
}

// Mapper returns a mapper if the value is an object.
func (v Value) Mapper() (Mapper, error) {
	if v.kind != ObjectKind {
		return nil, fmt.Errorf("%w: requires an object, not %v", ErrInvalidKind, v.kind)
	}

	return v.v.(Mapper), nil
}

// Indexer returns an indexer if the value is an array.
func (v Value) Indexer() (Indexer, error) {
	if v.kind != ArrayKind {
		return nil, fmt.Errorf("%w: requires an array, not %v", ErrInvalidKind, v.kind)
	}

	return v.v.(Indexer), nil
}

// Float returns a number as a float64
func (v Value) Float() (float64, error) {
	if v.kind != NumberKind {
		return 0, fmt.Errorf("%w: conversion to float requires number, not %v", ErrInvalidKind, v.kind)
	}

	return v.v.(float64), nil
}

// Int64 returns a number as an int64
func (v Value) Int64() (int64, error) {
	if v.kind != NumberKind {
		return 0, fmt.Errorf("%w: conversion to int64 requires number, not %v", ErrInvalidKind, v.kind)
	}

	return int64(v.v.(float64)), nil
}

// Bool returns the value as a boolean
func (v Value) Bool() (bool, error) {
	if v.kind != BoolKind {
		return false, fmt.Errorf("%w: requires a bool, not %v", ErrInvalidKind, v.kind)
	}

	return v.v.(bool), nil
}

// Len returns the length of strings, arrays and objects.
func (v Value) Len() (int, error) {
	switch v.kind {
	case StringKind:
		return utf8.RuneCountInString(v.v.(string)), nil

	case ArrayKind:
		return v.v.(Indexer).Len(), nil

	case ObjectKind:
		return v.v.(Mapper).Len(), nil

	default:
		return 0, ErrInvalidKind
	}
}

// Truthy returns if the value is "truthy" depending on the type:
//
// null:   false
// bool:   true if true
// number: true if value > 0
// string: true if length > 0
// array:  true if length > 0
// object: true if length > 0
// func:   true
func (v Value) Truthy() bool {
	switch v.kind {
	case BoolKind:
		return v.v.(bool)

	case StringKind:
		return len(v.v.(string)) > 0

	case NumberKind:
		return v.v.(float64) != 0

	case ObjectKind:
		return v.v.(Mapper).Len() > 0

	case ArrayKind:
		return v.v.(Indexer).Len() > 0

	case NullKind:
		return false

	case FuncKind:
		return true

	default:
		panic("unknown value type (truthy)")
	}
}

// String returns a string representation of the value.
//
// For values that are of kind String, this returns the actual string value.
//
// Object and Array kinds are serialized to JSON.
func (v Value) String() string {
	complexFmt := func(v Value) string {
		switch v.Kind() {
		case StringKind:
			return strconv.Quote(v.String())

		default:
			return v.String()
		}
	}

	switch v.kind {
	case StringKind:
		return v.v.(string)

	case NullKind:
		return "<null>"

	case NumberKind:
		return strconv.FormatFloat(v.v.(float64), 'g', 6, 64)

	case FuncKind:
		return "<func>"

	case ArrayKind, ObjectKind:
		return pretty(v, 0, false, func(v Value, depth int, indent bool) string {
			return complexFmt(v)
		})

	default:
		return fmt.Sprintf("%v", v.v)
	}
}
