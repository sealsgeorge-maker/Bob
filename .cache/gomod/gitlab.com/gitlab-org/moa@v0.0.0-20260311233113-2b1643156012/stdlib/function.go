package stdlib

import (
	"fmt"

	"gitlab.com/gitlab-org/moa/value"
)

type Function struct {
	Name   string
	Params []Param
	Impl   func(v ...value.Value) (value.Value, error)
}

type Param struct {
	Name     string
	Kind     value.Kind
	Variadic bool
	Default  value.Value
}

func (fn *Function) Value() value.Value {
	// validate optional and variadic
	hasOptional := false
	for idx, param := range fn.Params {
		if param.Variadic && idx != len(fn.Params)-1 {
			panic("only last parameter can be variadic")
		}

		isOptional := param.Default.Kind() != value.NullKind
		if hasOptional && !isOptional && !param.Variadic {
			panic("required parameters cannot follow optional parameters")
		}
		if isOptional {
			hasOptional = true
		}
	}

	return value.Func(func(v ...value.Value) (value.Value, error) {
		minArgs := 0
		for _, param := range fn.Params {
			isOptional := param.Default.Kind() != value.NullKind
			if !isOptional && !param.Variadic {
				minArgs++
			}
		}

		if len(v) < minArgs {
			return value.Null(), fmt.Errorf("%v: expected at least %d arguments, got %d", fn.Name, minArgs, len(v))
		}

		finalArgs := make([]value.Value, 0, len(v))

		for idx, param := range fn.Params {
			switch {
			case param.Variadic:
				if param.Kind != value.NullKind {
					for i, val := range v[idx:] {
						if val.Kind() != param.Kind {
							return value.Null(), fmt.Errorf("%v: variadic argument %v[%d] expects type %v, got %v", fn.Name, param.Name, i, param.Kind, val.Kind())
						}
					}
				}
				finalArgs = append(finalArgs, v[idx:]...)

			case idx >= len(v):
				isOptional := param.Default.Kind() != value.NullKind
				if !isOptional {
					return value.Null(), fmt.Errorf("%v: missing required argument %v", fn.Name, param.Name)
				}
				finalArgs = append(finalArgs, param.Default)

			case param.Kind != value.NullKind && v[idx].Kind() != param.Kind:
				return value.Null(), fmt.Errorf("%v: argument %v expects type %v, got %v", fn.Name, param.Name, param.Kind, v[idx].Kind())

			default:
				finalArgs = append(finalArgs, v[idx])
			}
		}

		if len(fn.Params) > 0 && !fn.Params[len(fn.Params)-1].Variadic && len(v) > len(fn.Params) {
			return value.Null(), fmt.Errorf("%v: expected at most %d arguments, got %d", fn.Name, len(fn.Params), len(v))
		}

		val, err := fn.Impl(finalArgs...)
		if err != nil {
			return val, fmt.Errorf("%v: %w", fn.Name, err)
		}

		return val, nil
	})
}
