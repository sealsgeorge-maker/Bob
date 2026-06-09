package schema

import (
	"fmt"

	"go.yaml.in/yaml/v3"
)

var (
	_ yaml.Unmarshaler = &Signature{}
)

// Signature contains the inputs and outputs of the step.
type Signature struct {
	Inputs  map[string]Input `yaml:"inputs,omitempty"`
	Outputs any              `yaml:"outputs,omitempty"`
}

func (s *Signature) UnmarshalYAML(value *yaml.Node) error {
	type Default Signature
	d := (*Default)(s)
	err := value.Decode(d)
	if err != nil {
		return err
	}
	return s.unmarshalOutputs()
}

func (s *Signature) unmarshalOutputs() error {
	if s.Outputs == nil {
		return nil
	}
	switch v := s.Outputs.(type) {
	case string:
		return nil
	case map[string]any:
		data, err := yaml.Marshal(v)
		if err != nil {
			return fmt.Errorf("reifying outputs: %w", err)
		}
		outputs := &Outputs{}
		err = yaml.Unmarshal(data, outputs)
		if err != nil {
			return fmt.Errorf("reifying outputs: %w", err)
		}
		s.Outputs = outputs
		return nil
	default:
		return fmt.Errorf("unsupported type: %T", v)
	}
}
