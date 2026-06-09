package schema

import (
	"fmt"

	"gitlab.com/gitlab-org/step-runner/proto"
)

// Spec is a document describing the interface of a step.
type Spec struct {
	Spec *Signature `yaml:"spec,omitempty"`
}

func (spec *Spec) validate() error {
	if spec.Spec == nil {
		return nil
	}
	for k, v := range spec.Spec.Inputs {
		if err := validateIdentifier(k, "input name"); err != nil {
			return err
		}
		if v.Type != nil {
			switch *v.Type {
			case InputTypeArray, InputTypeBoolean, InputTypeNumber, InputTypeString, InputTypeStruct:
			default:
				return fmt.Errorf("input %q: invalid type %q", k, string(*v.Type))
			}
		}
	}
	if s, ok := spec.Spec.Outputs.(string); ok && s != "delegate" {
		return fmt.Errorf("outputs: invalid value %q, must be \"delegate\"", s)
	}
	if outputs, ok := spec.Spec.Outputs.(*Outputs); ok {
		for k, v := range *outputs {
			if err := validateIdentifier(k, "output name"); err != nil {
				return err
			}
			if v.Type != nil {
				switch *v.Type {
				case OutputTypeArray, OutputTypeBoolean, OutputTypeNumber, OutputTypeString, OutputTypeStruct:
				default:
					return fmt.Errorf("output %q: invalid type %q", k, string(*v.Type))
				}
			}
		}
	}
	return nil
}

func (spec *Spec) Compile() (*proto.Spec, error) {
	if err := spec.validate(); err != nil {
		return nil, err
	}
	protoSpec := &proto.Spec{Spec: &proto.Spec_Content{}}
	inputs := map[string]*proto.Spec_Content_Input{}
	if spec.Spec == nil {
		spec.Spec = &Signature{}
	}
	for k, v := range spec.Spec.Inputs {
		protoV, err := v.compile()
		if err != nil {
			return nil, fmt.Errorf("compiling input[%q]: %v: %w", k, v, err)
		}
		inputs[k] = protoV
	}
	protoSpec.Spec.Inputs = inputs
	outputs := map[string]*proto.Spec_Content_Output{}
	switch o := spec.Spec.Outputs.(type) {
	case string:
		protoSpec.Spec.OutputMethod = proto.OutputMethod_delegate
	case *Outputs:
		protoSpec.Spec.OutputMethod = proto.OutputMethod_outputs
		for k, v := range *o {
			protoV, err := v.compile()
			if err != nil {
				return nil, fmt.Errorf("compiling output[%q]: %v: %w", k, v, err)
			}
			outputs[k] = protoV
		}
	case nil:
		protoSpec.Spec.OutputMethod = proto.OutputMethod_outputs
	default:
		return nil, fmt.Errorf("unsupported type: %T", spec.Spec.Outputs)
	}
	protoSpec.Spec.Outputs = outputs
	return protoSpec, nil
}
