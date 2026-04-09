package runner

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"
)

func TestValueToKind(t *testing.T) {
	tests := []struct {
		name     string
		value    *structpb.Value
		expected Kind
		wantErr  string
	}{
		{
			name:     "null value",
			value:    structpb.NewNullValue(),
			expected: KindNull,
		},
		{
			name:     "number value",
			value:    structpb.NewNumberValue(42),
			expected: KindNumber,
		},
		{
			name:     "string value",
			value:    structpb.NewStringValue("hello"),
			expected: KindString,
		},
		{
			name:     "bool value",
			value:    structpb.NewBoolValue(true),
			expected: KindBool,
		},
		{
			name: "struct value",
			value: func() *structpb.Value {
				s, _ := structpb.NewStruct(map[string]interface{}{
					"key": "value",
				})
				return structpb.NewStructValue(s)
			}(),
			expected: KindStruct,
		},
		{
			name: "list value",
			value: func() *structpb.Value {
				l, err := structpb.NewList([]interface{}{"a", "b", "c"})
				require.NoError(t, err)

				return structpb.NewListValue(l)
			}(),
			expected: KindList,
		},
		{
			name:     "unknown-kind",
			value:    &structpb.Value{},
			expected: KindNull,
			wantErr:  "unknown kind <nil>",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ValueToKind(tt.value)

			if tt.wantErr != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tt.wantErr)
			} else {
				require.NoError(t, err)
				require.Equal(t, tt.expected, got)
			}
		})
	}
}
