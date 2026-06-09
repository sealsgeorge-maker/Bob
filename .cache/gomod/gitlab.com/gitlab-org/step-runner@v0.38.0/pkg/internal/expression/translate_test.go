package expression

import (
	"testing"

	"github.com/stretchr/testify/require"
	"gitlab.com/gitlab-org/moa/value"
	"google.golang.org/protobuf/types/known/structpb"
)

func TestStructPbValueToMoaValue(t *testing.T) {
	t.Run("nil input returns null", func(t *testing.T) {
		require.Equal(t, value.NullKind, StructPbValueToMoaValue(nil).Kind())
	})

	t.Run("null value returns null", func(t *testing.T) {
		require.Equal(t, value.NullKind, StructPbValueToMoaValue(structpb.NewNullValue()).Kind())
	})

	t.Run("number value conversion", func(t *testing.T) {
		result := StructPbValueToMoaValue(structpb.NewNumberValue(42.5))
		require.Equal(t, value.NumberKind, result.Kind())

		floatVal, err := result.Float()
		require.NoError(t, err)
		require.Equal(t, 42.5, floatVal)
	})

	t.Run("string value conversion", func(t *testing.T) {
		result := StructPbValueToMoaValue(structpb.NewStringValue("hello world"))
		require.Equal(t, value.StringKind, result.Kind())
		require.Equal(t, "hello world", result.String())
	})

	t.Run("bool value conversion - true", func(t *testing.T) {
		result := StructPbValueToMoaValue(structpb.NewBoolValue(true))
		require.Equal(t, value.BoolKind, result.Kind())
		require.True(t, result.Truthy())
	})

	t.Run("bool value conversion - false", func(t *testing.T) {
		result := StructPbValueToMoaValue(structpb.NewBoolValue(false))
		require.Equal(t, value.BoolKind, result.Kind())
		require.False(t, result.Truthy())
	})

	t.Run("empty list value conversion", func(t *testing.T) {
		result := StructPbValueToMoaValue(structpb.NewListValue(&structpb.ListValue{Values: []*structpb.Value{}}))
		indexer, err := result.Indexer()
		require.NoError(t, err)
		require.Equal(t, 0, indexer.Len())
	})

	t.Run("list value conversion", func(t *testing.T) {
		innerList := structpb.NewListValue(&structpb.ListValue{
			Values: []*structpb.Value{
				structpb.NewStringValue("nested"),
				structpb.NewNumberValue(456),
			},
		})

		pbVal := structpb.NewListValue(&structpb.ListValue{
			Values: []*structpb.Value{structpb.NewStringValue("outer"), innerList},
		})

		indexer, err := StructPbValueToMoaValue(pbVal).Indexer()
		require.NoError(t, err)
		require.Equal(t, 2, indexer.Len())

		// check nested list
		nestedItem, err := indexer.Index(1)
		require.NoError(t, err)
		nestedIndexer, err := nestedItem.Indexer()
		require.NoError(t, err)
		require.Equal(t, 2, nestedIndexer.Len())
	})

	t.Run("empty struct value conversion", func(t *testing.T) {
		result := StructPbValueToMoaValue(structpb.NewStructValue(&structpb.Struct{Fields: map[string]*structpb.Value{}}))
		mapper, err := result.Mapper()
		require.NoError(t, err)
		require.Equal(t, 0, mapper.Len())
	})

	t.Run("struct value conversion", func(t *testing.T) {
		fields := map[string]*structpb.Value{
			"name": structpb.NewStringValue("John"),
			"address": structpb.NewStructValue(&structpb.Struct{
				Fields: map[string]*structpb.Value{
					"number": structpb.NewNumberValue(42),
					"street": structpb.NewStringValue("Wallaby Way"),
				},
			}),
		}

		result := StructPbValueToMoaValue(structpb.NewStructValue(&structpb.Struct{Fields: fields}))
		mapper, err := result.Mapper()
		require.NoError(t, err)
		require.Equal(t, 2, mapper.Len())

		// check nested struct
		name, err := mapper.Attr("name")
		require.NoError(t, err)
		require.Equal(t, "John", name.String())

		address, err := mapper.Attr("address")
		require.NoError(t, err)
		addressMapper, err := address.Mapper()
		require.NoError(t, err)

		number, err := addressMapper.Attr("number")
		require.NoError(t, err)
		numberAsFloat, err := number.Float()
		require.NoError(t, err)
		require.Equal(t, float64(42), numberAsFloat)

		street, err := addressMapper.Attr("street")
		require.NoError(t, err)
		require.Equal(t, "Wallaby Way", street.String())
	})
}

func TestMoaValueToStructPbValue(t *testing.T) {
	t.Run("null value", func(t *testing.T) {
		result, err := MoaValueToStructPbValue(value.Null())
		require.NoError(t, err)
		require.Equal(t, structpb.NewNullValue(), result)
	})

	t.Run("number values", func(t *testing.T) {
		result, err := MoaValueToStructPbValue(value.Number(3.14))
		require.NoError(t, err)
		require.Equal(t, structpb.NewNumberValue(3.14), result)
	})

	t.Run("string values", func(t *testing.T) {
		result, err := MoaValueToStructPbValue(value.String("🚀 rocket"))
		require.NoError(t, err)
		require.Equal(t, structpb.NewStringValue("🚀 rocket"), result)
	})

	t.Run("bool values", func(t *testing.T) {
		result, err := MoaValueToStructPbValue(value.Bool(false))
		require.NoError(t, err)
		require.Equal(t, structpb.NewBoolValue(false), result)
	})

	t.Run("array values", func(t *testing.T) {
		list := value.NewList(
			value.String("1"),
			value.NewList(
				value.String("a")))
		result, err := MoaValueToStructPbValue(list)
		require.NoError(t, err)

		expected := structpb.NewListValue(&structpb.ListValue{Values: []*structpb.Value{
			structpb.NewStringValue("1"),
			structpb.NewListValue(&structpb.ListValue{Values: []*structpb.Value{
				structpb.NewStringValue("a"),
			}}),
		}})
		require.Equal(t, expected, result)
	})

	t.Run("object values", func(t *testing.T) {
		input := value.MustMap(
			value.String("name"), value.String("Fred"),
			value.String("address"), value.MustMap(value.String("city"), value.String("london")))
		result, err := MoaValueToStructPbValue(input)
		require.NoError(t, err)

		expected := structpb.NewStructValue(&structpb.Struct{
			Fields: map[string]*structpb.Value{
				"name": structpb.NewStringValue("Fred"),
				"address": structpb.NewStructValue(&structpb.Struct{Fields: map[string]*structpb.Value{
					"city": structpb.NewStringValue("london"),
				}}),
			},
		})
		require.Equal(t, expected, result)
	})

	t.Run("function value - unsupported", func(t *testing.T) {
		function := value.Func(func(v ...value.Value) (value.Value, error) { return value.Null(), nil })
		_, err := MoaValueToStructPbValue(function)
		require.Error(t, err)
		require.Contains(t, err.Error(), "converting to function: not supported")
	})
}
