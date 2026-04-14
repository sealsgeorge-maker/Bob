package bldr

import (
	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/proto"
)

type FunctionDescriptorBuilder struct {
	spec       *proto.Spec
	definition *proto.Definition
}

func FunctionDescriptor() *FunctionDescriptorBuilder {
	return &FunctionDescriptorBuilder{
		spec:       ProtoSpec().Build(),
		definition: ProtoDef().Build(),
	}
}

func (bldr *FunctionDescriptorBuilder) WithSpec(spec *proto.Spec) *FunctionDescriptorBuilder {
	bldr.spec = spec
	return bldr
}

func (bldr *FunctionDescriptorBuilder) WithDefinition(definition *proto.Definition) *FunctionDescriptorBuilder {
	bldr.definition = definition
	return bldr
}

func (bldr *FunctionDescriptorBuilder) Build() *runner.FunctionDescriptor {
	return runner.NewFunctionDescriptor(bldr.spec, bldr.definition, "")
}
