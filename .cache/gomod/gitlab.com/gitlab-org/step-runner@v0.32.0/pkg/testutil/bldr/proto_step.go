package bldr

import (
	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/proto"
)

type ProtoStepBuilder struct {
	name    string
	funcRef *proto.Step_Reference
	env     map[string]string
	inputs  map[string]*structpb.Value
}

func ProtoStep() *ProtoStepBuilder {
	return &ProtoStepBuilder{
		name:    "step-name",
		funcRef: &proto.Step_Reference{Filename: "func.yml"},
		env:     map[string]string{},
		inputs:  map[string]*structpb.Value{},
	}
}

func (bldr *ProtoStepBuilder) WithEnvVar(name, value string) *ProtoStepBuilder {
	bldr.env[name] = value
	return bldr
}

func (bldr *ProtoStepBuilder) WithInput(name string, value *structpb.Value) *ProtoStepBuilder {
	bldr.inputs[name] = value
	return bldr
}

func (bldr *ProtoStepBuilder) Build() *proto.Step {
	return &proto.Step{
		Name:   bldr.name,
		Step:   bldr.funcRef,
		Env:    bldr.env,
		Inputs: bldr.inputs,
	}
}
