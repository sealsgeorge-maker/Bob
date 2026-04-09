package runner

import (
	"fmt"
	"strconv"

	"google.golang.org/protobuf/types/known/structpb"
)

type Kind int

const (
	KindNull Kind = iota + 1 // same types as structpb.Value Kind
	KindNumber
	KindString
	KindBool
	KindStruct
	KindList
)

func ValueToKind(value *structpb.Value) (Kind, error) {
	switch value.GetKind().(type) {
	case *structpb.Value_NullValue:
		return KindNull, nil
	case *structpb.Value_NumberValue:
		return KindNumber, nil
	case *structpb.Value_StringValue:
		return KindString, nil
	case *structpb.Value_BoolValue:
		return KindBool, nil
	case *structpb.Value_StructValue:
		return KindStruct, nil
	case *structpb.Value_ListValue:
		return KindList, nil
	default:
		return KindNull, fmt.Errorf("unknown kind %v", value.GetKind())
	}
}

func (k Kind) String() string {
	switch k {
	case KindNull:
		return "null"
	case KindNumber:
		return "number"
	case KindString:
		return "string"
	case KindBool:
		return "bool"
	case KindStruct:
		return "struct"
	case KindList:
		return "list"
	default:
		return strconv.Itoa(int(k))
	}
}
