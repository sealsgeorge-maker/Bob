package runner

import (
	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/proto"
)

// FunctionDescriptor describes a Function that has been fetched
type FunctionDescriptor struct {
	spec       *proto.Spec       // the specification of the function
	definition *proto.Definition // the definition of the function
	dir        string            // the directory where the function was downloaded, or empty if there is no such directory
}

// NewFunctionDescriptor creates a FunctionDescriptor
// If the function has been fetched, directory should be the location where the function files are downloaded
// If the function is dynamic, dir should be empty string
func NewFunctionDescriptor(spec *proto.Spec, definition *proto.Definition, dir string) *FunctionDescriptor {
	return &FunctionDescriptor{
		spec:       spec,
		definition: definition,
		dir:        dir,
	}
}

func (sd *FunctionDescriptor) ToProto() *proto.SpecDefinition {
	return &proto.SpecDefinition{
		Spec:       sd.spec,
		Definition: sd.definition,
	}
}

func (sd *FunctionDescriptor) Dir() string {
	return sd.dir
}

func (sd *FunctionDescriptor) SpecInputs() map[string]*proto.Spec_Content_Input {
	return sd.spec.Spec.Inputs
}

func (sd *FunctionDescriptor) SpecOutputs() map[string]*proto.Spec_Content_Output {
	return sd.spec.Spec.Outputs
}

func (sd *FunctionDescriptor) IsTypeExec() bool {
	return sd.definition.Type == proto.DefinitionType_exec
}

func (sd *FunctionDescriptor) IsTypeSteps() bool {
	return sd.definition.Type == proto.DefinitionType_steps
}

func (sd *FunctionDescriptor) IsTypeFunction() bool {
	return sd.definition.Type == proto.DefinitionType_function_def
}

func (sd *FunctionDescriptor) FunctionName() string {
	return sd.definition.Delegate
}

func (sd *FunctionDescriptor) Steps() []*proto.Step {
	return sd.definition.Steps
}

func (sd *FunctionDescriptor) DescribeType() string {
	return sd.definition.Type.String()
}

func (sd *FunctionDescriptor) ExecCommand() []string {
	return sd.definition.Exec.Command
}

func (sd *FunctionDescriptor) Env() map[string]string {
	return sd.definition.Env
}

func (sd *FunctionDescriptor) ExecWorkDir() string {
	return sd.definition.Exec.WorkDir
}

func (sd *FunctionDescriptor) IsDelegateOutputs() bool {
	return sd.spec.Spec.OutputMethod == proto.OutputMethod_delegate
}

func (sd *FunctionDescriptor) DelegateTo() string {
	return sd.definition.Delegate
}

func (sd *FunctionDescriptor) DefinitionOutputs() map[string]*structpb.Value {
	return sd.definition.Outputs
}

func (sd *FunctionDescriptor) SpecInputWithName(name string) (*proto.Spec_Content_Input, bool) {
	input, ok := sd.spec.Spec.Inputs[name]
	return input, ok
}
