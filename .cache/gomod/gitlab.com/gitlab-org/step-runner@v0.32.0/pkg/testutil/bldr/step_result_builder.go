package bldr

import (
	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/proto"
)

type StepResultBuilder struct {
	funcDesc *runner.FunctionDescriptor
	status   proto.StepResult_Status
	step     *proto.Step
	outputs  map[string]*structpb.Value
}

func StepResult() *StepResultBuilder {
	return &StepResultBuilder{
		funcDesc: FunctionDescriptor().Build(),
		status:   proto.StepResult_success,
		step:     nil,
		outputs:  map[string]*structpb.Value{},
	}
}

func (bldr *StepResultBuilder) WithOutput(name string, value *structpb.Value) *StepResultBuilder {
	bldr.outputs[name] = value
	return bldr
}

func (bldr *StepResultBuilder) WithSpecDef(funcDesc *runner.FunctionDescriptor) *StepResultBuilder {
	bldr.funcDesc = funcDesc
	return bldr
}

func (bldr *StepResultBuilder) WithFailedStatus() *StepResultBuilder {
	bldr.status = proto.StepResult_failure
	return bldr
}

func (bldr *StepResultBuilder) WithSuccessStatus() *StepResultBuilder {
	bldr.status = proto.StepResult_success
	return bldr
}

func (bldr *StepResultBuilder) Build() *proto.StepResult {
	return &proto.StepResult{
		Step:           bldr.step,
		SpecDefinition: bldr.funcDesc.ToProto(),
		Status:         bldr.status,
		Outputs:        bldr.outputs,
		Exports:        make(map[string]string),
		Env:            nil,
		ExecResult:     &proto.StepResult_ExecResult{},
		SubStepResults: nil,
	}
}
