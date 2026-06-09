package stdlib

import (
	"fmt"
	"iter"

	"gitlab.com/gitlab-org/moa/value"
)

type Env struct {
	funcs    map[string]value.Value
	contexts map[string]value.Value
	keys     []value.Value
	marks    uint16
}

func NewEnv() *Env {
	return &Env{
		funcs:    make(map[string]value.Value),
		contexts: make(map[string]value.Value),
	}
}

func (env *Env) Value() value.Value {
	return value.Object(env)
}

func (env *Env) RegisterFunction(fn ...Function) {
	for _, fn := range fn {
		env.funcs[fn.Name] = fn.Value()
	}
}

func (env *Env) AddContext(name string, val value.Value) {
	env.contexts[name] = val
	env.keys = append(env.keys, value.String(name))
}

func (env *Env) Get(key value.Value) (value.Value, error) {
	if key.Kind() != value.StringKind {
		return value.Null(), fmt.Errorf("%w: %v requires string key not %v", value.ErrInvalidKey, value.ObjectKind, key.Kind())
	}

	return env.Attr(key.String())
}

func (env *Env) Attr(name string) (value.Value, error) {
	if val, ok := env.funcs[name]; ok {
		return val.WithMarks(env.marks), nil
	}

	if val, ok := env.contexts[name]; ok {
		return val.WithMarks(env.marks), nil
	}

	return value.Null(), value.ErrAttributeNotFound
}

func (env *Env) All() iter.Seq2[value.Value, value.Value] {
	return func(yield func(value.Value, value.Value) bool) {
		for _, key := range env.keys {
			if !yield(key.WithMarks(env.marks), env.contexts[key.String()].WithMarks(env.marks)) {
				return
			}
		}
	}
}

func (env *Env) Values() iter.Seq[value.Value] {
	return func(yield func(value.Value) bool) {
		for _, key := range env.keys {
			if !yield(env.contexts[key.String()].WithMarks(env.marks)) {
				return
			}
		}
	}
}

func (env *Env) Keys() iter.Seq[value.Value] {
	return func(yield func(value.Value) bool) {
		for _, v := range env.keys {
			if !yield(v.WithMarks(env.marks)) {
				return
			}
		}
	}
}

func (env *Env) Len() int {
	return len(env.keys)
}

func (env *Env) WithMarks(marks uint16) value.Mapper {
	if env.marks&marks == marks {
		return env
	}

	return &Env{funcs: env.funcs, contexts: env.contexts, keys: env.keys, marks: env.marks | marks}
}
