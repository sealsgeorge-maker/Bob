package runner

import "google.golang.org/protobuf/types/known/structpb"

type JobVariables map[string]*structpb.Value

func (v JobVariables) StringValueOf(key string) string {
	return v[key].GetStringValue()
}

func (v JobVariables) ProjectDir() string {
	return v.StringValueOf("CI_PROJECT_DIR")
}
