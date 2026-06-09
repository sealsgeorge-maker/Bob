package stdlib

import (
	"encoding/base64"
	"fmt"
	"time"

	"gitlab.com/gitlab-org/moa/value"
)

var nowFunc = time.Now

func Functions() []Function {
	return funcs
}

func ExperimentalFunctions() []Function {
	return testFuncs
}

var funcs = []Function{
	{
		Name: "str",
		Params: []Param{
			{Name: "val"},
		},
		Impl: func(v ...value.Value) (value.Value, error) {
			return value.String(v[0].String()).WithMarks(v[0].Marks(true)), nil
		},
	},
	{
		Name: "num",
		Params: []Param{
			{Name: "val"},
		},
		Impl: func(v ...value.Value) (value.Value, error) {
			num, err := value.ParseNumber(v[0].String())
			if err != nil {
				return value.Null(), err
			}

			return num.WithMarks(v[0].Marks(false)), nil
		},
	},
	{
		Name: "bool",
		Params: []Param{
			{Name: "val"},
		},
		Impl: func(v ...value.Value) (value.Value, error) {
			return value.Bool(v[0].Truthy()).WithMarks(v[0].Marks(false)), nil
		},
	},
}

// testFuncs is a mix of functions that might be promoted to stdlib functions,
// or are just here to test function/registration.
var testFuncs = []Function{
	// string
	{
		Name: "truncate",
		Params: []Param{
			{Name: "val", Kind: value.StringKind},
			{Name: "offset", Kind: value.NumberKind},
			{Name: "length", Kind: value.NumberKind, Default: value.Bool(false)},
		},
		Impl: func(v ...value.Value) (value.Value, error) {
			val := v[0].String()
			offset, _ := v[1].Int64()
			length, _ := v[2].Int64()
			total := int64(len(val))

			// if length is the default value (false), then set it to
			// remaining string length from offset
			if v[2].Kind() != value.NumberKind {
				length = total
			}

			// clamp
			offset = max(0, min(offset, total))
			endIdx := min(offset+max(0, length), total)

			return value.String(val[offset:endIdx]).WithMarks(v[0].Marks(false)), nil
		},
	},

	// math
	{
		Name: "min",
		Params: []Param{
			{Name: "val", Variadic: true},
		},
		Impl: func(v ...value.Value) (value.Value, error) {
			if len(v) == 0 {
				return value.Null(), nil
			}

			// min can support any type, but they must be the same
			kind := v[0].Kind()
			result := v[0]
			for _, v := range v[1:] {
				if v.Kind() != kind {
					return value.Null(), fmt.Errorf("%w: values passed to min must be the same kind", value.ErrInvalidKind)
				}

				less, err := v.LessThan(result)
				if err != nil {
					return value.Null(), err
				}
				if less.Truthy() {
					result = v
				}
			}

			return result, nil
		},
	},

	// time
	{
		Name: "now",
		Params: []Param{
			{Name: "format", Kind: value.StringKind, Default: value.String(time.RFC3339)},
		},
		Impl: func(v ...value.Value) (value.Value, error) {
			return value.String(nowFunc().Format(v[0].String())), nil
		},
	},

	// encodings
	{
		Name: "base64_encode",
		Params: []Param{
			{Name: "val", Kind: value.StringKind},
		},
		Impl: func(v ...value.Value) (value.Value, error) {
			return value.String(base64.StdEncoding.EncodeToString([]byte(v[0].String()))).WithMarks(v[0].Marks(false)), nil
		},
	},
	{
		Name: "base64_decode",
		Params: []Param{
			{Name: "val", Kind: value.StringKind},
		},
		Impl: func(v ...value.Value) (value.Value, error) {
			decoded, err := base64.StdEncoding.DecodeString(v[0].String())
			if err != nil {
				return value.Null(), err
			}
			return value.String(string(decoded)).WithMarks(v[0].Marks(false)), nil
		},
	},
}
