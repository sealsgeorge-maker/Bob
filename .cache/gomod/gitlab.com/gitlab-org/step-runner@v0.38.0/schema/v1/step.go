package schema

import (
	"fmt"

	"go.yaml.in/yaml/v3"
	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/proto"
)

var (
	_ yaml.Unmarshaler = &Step{}
)

// Inputs is a map of step input names to structured values.
type StepInputs map[string]interface{}

// Outputs are the output values for a sequence. They can reference the outputs of
// sub-steps.
type StepOutputs map[string]interface{}

// Step is a unit of execution.
type Step struct {
	// Action is a GitHub action to run.
	Action *string `json:"action,omitempty" yaml:"action,omitempty"`

	// Delegate selects a step by name which will produce the outputs a run.
	Delegate *string `json:"delegate,omitempty" yaml:"delegate,omitempty"`

	// Env is a map of environment variable names to string values.
	Env map[string]string `json:"env,omitempty" yaml:"env,omitempty"`

	// Exec is a command to run.
	Exec *Exec `json:"exec,omitempty" yaml:"exec,omitempty"`

	// Inputs is a map of step input names to structured values.
	Inputs StepInputs `json:"inputs,omitempty" yaml:"inputs,omitempty"`

	// Name is a unique identifier for this step.
	Name *string `json:"name,omitempty" yaml:"name,omitempty"`

	// Outputs are the output values for a sequence. They can reference the outputs of
	// sub-steps.
	Outputs StepOutputs `json:"outputs,omitempty" yaml:"outputs,omitempty"`

	// Script is a shell script to evaluate.
	Script *string `json:"script,omitempty" yaml:"script,omitempty"`

	// Step is a reference to another step to invoke (deprecated)
	Step any `json:"step,omitempty" yaml:"step,omitempty"`

	// Func is a reference to a function to invoke
	Func any `json:"func,omitempty" yaml:"func,omitempty"`

	// Run is a list of sub-steps to run.
	Run []Step `json:"run,omitempty" yaml:"run,omitempty"`
}

func (s *Step) UnmarshalYAML(value *yaml.Node) error {
	type Default Step
	d := (*Default)(s)
	err := value.Decode(d)
	if err != nil {
		return err
	}
	return s.unmarshalStep()
}

func (s *Step) unmarshalStep() error {
	if s.funcRef() == nil {
		return nil
	}
	switch funcRef := s.funcRef().(type) {
	case string:
		s.Func = funcRef
		s.Step = nil
		return nil
	case map[string]any:
		data, err := yaml.Marshal(funcRef)
		if err != nil {
			return fmt.Errorf("reifying function: %w", err)
		}
		ref := &Reference{}
		err = yaml.Unmarshal(data, ref)
		if err != nil {
			return fmt.Errorf("reifying function: %w", err)
		}
		s.Func = ref
		s.Step = nil
		return nil
	default:
		return fmt.Errorf("unsupported type: %T", funcRef)
	}
}

func (s *Step) Compile() (*proto.Definition, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	err := s.verifyOneTypeProvided()
	if err != nil {
		return nil, err
	}
	return s.compileToDefinitionProto()
}

func (s *Step) verifyOneTypeProvided() error {
	have := 0
	if s.Exec != nil {
		// Exec type step
		have++
	}
	if s.Run != nil {
		// Run type step
		have++
	}
	if have == 0 {
		return fmt.Errorf("at least one of `script, `action`, `run` or `exec` must be provided")
	}
	if have > 1 {
		return fmt.Errorf("only one of `script`, `action`, `run` or `exec` may be provided. have %v", have)
	}
	return nil
}

func (s *Step) compileToDefinitionProto() (*proto.Definition, error) {
	protoDef := &proto.Definition{}
	switch {
	case s.Exec != nil:
		protoDef.Type = proto.DefinitionType_exec
		protoDef.Exec = &proto.Definition_Exec{
			Command: s.Exec.Command,
		}
		if s.Exec.WorkDir != nil {
			protoDef.Exec.WorkDir = *s.Exec.WorkDir
		}
	case s.Run != nil:
		protoDef.Type = proto.DefinitionType_steps
		protoDef.Steps = make([]*proto.Step, len(s.Run))
		for i, ss := range s.Run {
			protoStep, err := (&ss).CompileStep()
			if err != nil {
				return nil, fmt.Errorf("compiling function[%v]: %v: %w", i, s.Name, err)
			}
			protoDef.Steps[i] = protoStep
		}
		protoDef.Outputs = map[string]*structpb.Value{}
		for k, v := range s.Outputs {
			protoV, err := compileValue(v)
			if err != nil {
				return nil, fmt.Errorf("compiling output[%q]: %v: %w", k, v, err)
			}
			protoDef.Outputs[k] = protoV
		}
	default:
		return nil, fmt.Errorf("could not determine function type")
	}
	protoDef.Env = s.Env
	if s.Delegate != nil {
		protoDef.Delegate = *s.Delegate
	}
	return protoDef, nil
}

func (s *Step) CompileStep() (*proto.Step, error) {
	err := s.compileScriptKeywordToStep()
	if err != nil {
		return nil, err
	}
	err = s.compileActionKeywordToStep()
	if err != nil {
		return nil, err
	}
	return s.compileToStepProto()
}

func (s *Step) compileScriptKeywordToStep() error {
	if s.Script == nil || *s.Script == "" {
		return nil
	}
	if s.funcRef() != nil {
		return fmt.Errorf("the `script` keyword cannot be used with the `func` keyword")
	}
	if s.Action != nil && *s.Action != "" {
		return fmt.Errorf("the `script` keyword cannot be used with the `action` keyword")
	}
	if len(s.Inputs) != 0 {
		return fmt.Errorf("the `script` keyword cannot be used with `inputs`")
	}

	s.Func = &proto.Step_Reference{
		Protocol: proto.StepReferenceProtocol_function,
		Path:     []string{"script"},
	}
	s.Step = nil

	s.Inputs = map[string]any{
		"script":             s.Script,
		"parent_export_file": "${{ export_file }}",
	}
	s.Script = nil
	return nil
}

func (s *Step) compileActionKeywordToStep() error {
	if s.Action == nil || *s.Action == "" {
		return nil
	}
	if s.funcRef() != nil {
		return fmt.Errorf("the `action` keyword cannot be used with the `func` keyword")
	}
	if s.Script != nil && *s.Script != "" {
		return fmt.Errorf("the `action` keyword cannot be used with the `script` keyword")
	}
	s.Func = &Reference{Git: NewGitReference("https://gitlab.com/components/action-runner", "main")}
	s.Inputs = map[string]any{
		"action": s.Action,
		"inputs": s.Inputs,
	}
	s.Action = nil
	return nil
}

func (s *Step) compileToStepProto() (*proto.Step, error) {
	protoInputs := map[string]*structpb.Value{}
	for k, v := range (map[string]any)(s.Inputs) {
		protoValue, err := compileValue(v)
		if err != nil {
			return nil, err
		}
		protoInputs[k] = protoValue
	}

	name := ""
	if s.Name != nil {
		name = *s.Name
	}

	var (
		ref *proto.Step_Reference
		err error
	)
	switch v := s.funcRef().(type) {
	case *proto.Step_Reference:
		ref = v
	case string:
		ref, err = shortReference(v).compile()
	case *Reference:
		ref, err = v.compile()
	default:
		err = fmt.Errorf("unsupported type: %T", v)
	}
	if err != nil {
		return nil, fmt.Errorf("compiling reference: %w", err)
	}

	if ref.Protocol == proto.StepReferenceProtocol_spec_def {
		// Inputs are not returned in the StepReference because there is no guarantee they will match those defined by the SpecDef
		// Each step has inputs when executed, so the step is free to inline these inputs into the returned SpecDef
		return &proto.Step{
			Name:   name,
			Step:   ref,
			Env:    s.Env,
			Inputs: nil,
		}, nil
	}

	return &proto.Step{
		Name:   name,
		Step:   ref,
		Env:    s.Env,
		Inputs: protoInputs,
	}, nil
}

func (s *Step) validate() error {
	if s.Script != nil || s.Action != nil || s.funcRef() != nil {
		if s.Name == nil || *s.Name == "" {
			return fmt.Errorf("field name: required")
		}
		if err := validateIdentifier(*s.Name, "field name"); err != nil {
			return err
		}
	}
	for k := range s.Env {
		if err := validateIdentifier(k, "env key"); err != nil {
			return err
		}
	}
	for k := range s.Inputs {
		if err := validateIdentifier(k, "input key"); err != nil {
			return err
		}
	}
	if s.Exec != nil && len(s.Exec.Command) == 0 {
		return fmt.Errorf("field command in exec: required")
	}
	for k := range s.Outputs {
		if err := validateIdentifier(k, "output key"); err != nil {
			return err
		}
	}
	if s.Run != nil {
		for i := range s.Run {
			if err := s.Run[i].validate(); err != nil {
				return fmt.Errorf("step[%d]: %w", i, err)
			}
		}
	}
	if ref, ok := s.funcRef().(*Reference); ok {
		switch {
		case ref.Git != nil && ref.OCI != nil:
			return fmt.Errorf("cannot use both git: and oci: fields, please specify only one function source")
		case ref.Git != nil:
			if ref.Git.Url == "" {
				return fmt.Errorf("field url in git: required")
			}
			if ref.Git.Rev == "" {
				return fmt.Errorf("field rev in git: required")
			}
		case ref.OCI != nil:
			if ref.OCI.Registry == "" {
				return fmt.Errorf("field registry in oci: required")
			}
			if ref.OCI.Repository == "" {
				return fmt.Errorf("field repository in oci: required")
			}
			if ref.OCI.Tag == "" {
				return fmt.Errorf("field tag in oci: required")
			}
		default:
			return fmt.Errorf("field git: or oci: required")
		}
	}
	return nil
}

func (s *Step) funcRef() any {
	if s.Func != nil {
		return s.Func
	}

	return s.Step
}
