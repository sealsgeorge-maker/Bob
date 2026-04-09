package eval

import (
	"fmt"
	"strings"
	"testing"

	"gitlab.com/gitlab-org/moa/value"
)

func TestEval_FunctionCalls(t *testing.T) {
	tests := []testCase{
		// Zero argument functions
		{"zero args function", "zero()", value.Number(0), ""},
		{"no args returns value", "getValue()", value.String("constant"), ""},

		// Single argument functions
		{"single arg identity", "identity(42)", value.Number(42), ""},
		{"single arg with string", "identity('hello')", value.String("hello"), ""},
		{"single arg with expression", "identity(5 + 3)", value.Number(8), ""},
		{"double function", "double(21)", value.Number(42), ""},

		// Multiple argument functions
		{"two args add", "add(10, 32)", value.Number(42), ""},
		{"three args sum", "sum(10, 20, 12)", value.Number(42), ""},
		{"multiple args with expressions", "add(5 * 2, 32)", value.Number(42), ""},
		{"max function", "max(5, 10, 3, 8)", value.Number(10), ""},
		{"min function", "min(5, 10, 3, 8)", value.Number(3), ""},

		// Function composition
		{"nested function calls", "double(double(10))", value.Number(40), ""},
		{"function as argument", "add(double(5), 32)", value.Number(42), ""},
		{"multiple nested", "add(double(10), double(11))", value.Number(42), ""},
		{"complex nesting", "double(add(10, 11))", value.Number(42), ""},

		// Functions with different types
		{"function returning string", "str('hello', ' world')", value.String("hello world"), ""},
		{"function returning bool", "equals(42, 42)", value.Bool(true), ""},
		{"function returning null", "returnNull()", value.Null(), ""},

		// Method-like calls (property access then call)
		{"call on object property", "obj.method()", value.String("called"), ""},
		{"call on nested property", "obj.nested.funcy(5)", value.Number(10), ""},
		{"call on array element", "funcs[0](42)", value.Number(84), ""},

		// Functions in expressions
		{"function in arithmetic", "double(10) + 22", value.Number(42), ""},
		{"function in comparison", "max(5, 10) > 8", value.Bool(true), ""},
		{"function in concatenation", "'result: ' + str(42)", value.String("result: 42"), ""},
		{"function in logical", "equals(1, 1) && equals(2, 2)", value.Bool(true), ""},

		// Functions with complex arguments
		{"function with object arg", `getProperty({"x": 42}, "x")`, value.Number(42), ""},
		{"function with array arg", "first([1, 2, 3])", value.Number(1), ""},
		{"function with null arg", "handleNull(null)", value.String("was null"), ""},

		// Error cases
		{"cannot call array", "[1, 2]()", value.Null(), "cannot call on type array"},
		{"cannot call object", "{}()", value.Null(), "cannot call"},
		{"cannot use function as value", "double", value.Null(), "cannot use function as value"},
		{"cannot store function in object", `{fn: double}`, value.Null(), "cannot use function as value"},
		{"cannot retrieve and call stored function", `{fn: double}['fn'](5)`, value.Null(), "cannot use function as value"},
		{"undefined function", "unknown()", value.Null(), "attribute not found"},
		{"wrong number of args", "add(1)", value.Null(), "wrong number of arguments"},
	}

	env := value.MustMap(
		value.String("zero"), value.Func(func(v ...value.Value) (value.Value, error) {
			return value.Number(0), nil
		}),
		value.String("getValue"), value.Func(func(v ...value.Value) (value.Value, error) {
			return value.String("constant"), nil
		}),
		value.String("identity"), value.Func(func(v ...value.Value) (value.Value, error) {
			if len(v) != 1 {
				return value.Null(), fmt.Errorf("wrong number of arguments")
			}
			return v[0], nil
		}),
		value.String("double"), value.Func(func(v ...value.Value) (value.Value, error) {
			if len(v) != 1 {
				return value.Null(), fmt.Errorf("wrong number of arguments")
			}

			val, err := v[0].Float()
			if err != nil {
				return value.Null(), err
			}

			return value.Number(val * 2), nil
		}),
		value.String("add"), value.Func(func(v ...value.Value) (value.Value, error) {
			if len(v) != 2 {
				return value.Null(), fmt.Errorf("wrong number of arguments")
			}

			f, err := floats(v[0], v[1])
			if err != nil {
				return value.Null(), err
			}

			return value.Number(f[0] + f[1]), nil
		}),
		value.String("sum"), value.Func(func(v ...value.Value) (value.Value, error) {
			var total float64
			for _, val := range v {
				val, err := val.Float()
				if err != nil {
					return value.Null(), err
				}

				total += val
			}
			return value.Number(total), nil
		}),
		value.String("max"), value.Func(func(v ...value.Value) (value.Value, error) {
			if len(v) == 0 {
				return value.Null(), nil
			}
			m := v[0]

			for _, val := range v[1:] {
				f, err := floats(val, m)
				if err != nil {
					return value.Null(), err
				}

				if f[0] > f[1] {
					m = val
				}
			}
			return m, nil
		}),
		value.String("min"), value.Func(func(v ...value.Value) (value.Value, error) {
			if len(v) == 0 {
				return value.Null(), nil
			}
			m := v[0]

			for _, val := range v[1:] {
				f, err := floats(val, m)
				if err != nil {
					return value.Null(), err
				}

				if f[0] < f[1] {
					m = val
				}
			}
			return m, nil
		}),
		value.String("str"), value.Func(func(v ...value.Value) (value.Value, error) {
			var sb strings.Builder
			for _, val := range v {
				sb.WriteString(val.String())
			}
			return value.String(sb.String()), nil
		}),
		value.String("equals"), value.Func(func(v ...value.Value) (value.Value, error) {
			if len(v) != 2 {
				return value.Null(), fmt.Errorf("wrong number of arguments")
			}
			return v[0].Equal(v[1]), nil
		}),
		value.String("returnNull"), value.Func(func(v ...value.Value) (value.Value, error) {
			return value.Null(), nil
		}),
		value.String("getProperty"), value.Func(func(v ...value.Value) (value.Value, error) {
			if len(v) != 2 {
				return value.Null(), fmt.Errorf("wrong number of arguments")
			}
			return v[0].Get(v[1])
		}),
		value.String("first"), value.Func(func(v ...value.Value) (value.Value, error) {
			if len(v) != 1 {
				return value.Null(), fmt.Errorf("wrong number of arguments")
			}
			indexer, err := v[0].Indexer()
			if err != nil {
				return value.Null(), err
			}

			val, err := indexer.Index(0)
			if err != nil {
				return value.Null(), err
			}
			return val, nil
		}),
		value.String("handleNull"), value.Func(func(v ...value.Value) (value.Value, error) {
			if len(v) != 1 {
				return value.Null(), fmt.Errorf("wrong number of arguments")
			}
			if v[0].Kind() == value.NullKind {
				return value.String("was null"), nil
			}
			return value.String("was not null"), nil
		}),
		value.String("obj"), value.MustMap(
			value.String("method"), value.Func(func(v ...value.Value) (value.Value, error) {
				return value.String("called"), nil
			}),
			value.String("nested"), value.MustMap(
				value.String("funcy"), value.Func(func(v ...value.Value) (value.Value, error) {
					val, err := v[0].Float()
					if err != nil {
						return value.Null(), err
					}

					return value.Number(val * 2), nil
				}),
			),
		),
		value.String("funcs"), value.NewList(
			value.Func(func(v ...value.Value) (value.Value, error) {
				val, err := v[0].Float()
				if err != nil {
					return value.Null(), err
				}

				return value.Number(val * 2), nil
			}),
		),
	)

	for _, tc := range tests {
		t.Run(tc.Name, tc.test(env))
	}
}

func floats(values ...value.Value) ([]float64, error) {
	floats := make([]float64, len(values))

	for i, val := range values {
		v, err := val.Float()
		if err != nil {
			return nil, err
		}

		floats[i] = v
	}

	return floats, nil
}
