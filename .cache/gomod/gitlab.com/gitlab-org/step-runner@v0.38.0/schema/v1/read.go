package schema

import (
	"bytes"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"
)

func ReadSteps(content string) (*Spec, *Step, error) {
	var (
		spec Spec
		step Step
	)

	if err := unmarshalSchema(content, &spec, &step); err != nil {
		return nil, nil, fmt.Errorf("unmarshaling: %w", err)
	}

	if err := validateSpec(spec); err != nil {
		return nil, nil, fmt.Errorf("validating spec schema: %w", err)
	}
	if err := validateStep(step); err != nil {
		return nil, nil, fmt.Errorf("validating function schema: %w", err)
	}

	return &spec, &step, nil
}

func WriteSteps(spec *Spec, step *Step) (string, error) {
	var buf bytes.Buffer
	e := yaml.NewEncoder(&buf)

	err := e.Encode(spec)
	if err != nil {
		return "", fmt.Errorf("encoding spec: %w", err)
	}

	err = e.Encode(step)
	if err != nil {
		return "", fmt.Errorf("encoding definition: %w", err)
	}

	err = e.Close()
	if err != nil {
		return "", fmt.Errorf("closing: %w", err)
	}
	return buf.String(), nil
}

func unmarshalSchema(input string, subjects ...any) error {
	d := yaml.NewDecoder(strings.NewReader(input))
	d.KnownFields(true)

	for _, subject := range subjects {
		err := d.Decode(subject)
		if err != nil {
			return fmt.Errorf("decoding: %w", err)
		}
	}

	return nil
}
