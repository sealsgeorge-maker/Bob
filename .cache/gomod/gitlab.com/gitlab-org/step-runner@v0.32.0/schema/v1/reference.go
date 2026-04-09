package schema

import (
	"encoding/json"
	"fmt"
	"strings"

	"gitlab.com/gitlab-org/step-runner/proto"
)

// Reference is a reference to a step in either a Git repository or an OCI image
type Reference struct {
	// Git corresponds to the JSON schema field "git".
	Git *GitReference `json:"git,omitempty" yaml:"git,omitempty" mapstructure:"git,omitempty"`

	// OCI corresponds to the JSON schema field "oci".
	OCI *OCIReference `json:"oci,omitempty" yaml:"oci,omitempty" mapstructure:"oci,omitempty"`
}

// UnmarshalJSON implements json.Unmarshaler.
func (r *Reference) UnmarshalJSON(b []byte) error {
	var raw map[string]interface{}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}

	_, gitDefined := raw["git"]
	_, ociDefined := raw["oci"]

	if gitDefined && ociDefined {
		return fmt.Errorf("cannot use both git: and oci: fields, please specify only one function source")
	}

	if !gitDefined && !ociDefined {
		return fmt.Errorf("field git: or oci: required")
	}

	type Plain Reference
	var plain Plain
	if err := json.Unmarshal(b, &plain); err != nil {
		return err
	}

	*r = Reference(plain)
	return nil
}

func (r *Reference) compile() (*proto.Step_Reference, error) {
	switch {
	case r.Git != nil && r.OCI != nil:
		return nil, fmt.Errorf("compiling reference: git and oci specified")
	case r.Git != nil:
		return r.compileGit()
	case r.OCI != nil:
		return r.compileOCI()
	default:
		return nil, fmt.Errorf("compiling reference: git or oci not specified")
	}
}

func (r *Reference) compileGit() (*proto.Step_Reference, error) {
	url := defaultHTTPS(r.Git.Url)
	s := &proto.Step_Reference{
		Protocol: proto.StepReferenceProtocol_git,
		Url:      url,
		Filename: "func.yml",
		Version:  r.Git.Rev,
	}
	if r.Git.Dir != nil {
		// nolint:staticcheck // SA1019
		s.Path = strings.Split(*r.Git.Dir, "/")
	}
	if r.Git.File != nil {
		s.Filename = *r.Git.File
	}
	return s, nil
}

func (r *Reference) compileOCI() (*proto.Step_Reference, error) {
	tag := r.OCI.Tag
	if tag == "" {
		tag = "latest"
	}

	var dir []string
	if r.OCI.Dir != nil {
		dir = strings.Split(*r.OCI.Dir, "/")
	}

	filename := "func.yml"
	if r.OCI.File != nil {
		filename = *r.OCI.File
	}

	return &proto.Step_Reference{
		Protocol:   proto.StepReferenceProtocol_oci,
		Registry:   r.OCI.Registry,
		Repository: r.OCI.Repository,
		Tag:        tag,
		Path:       dir,
		Filename:   filename,
	}, nil
}
