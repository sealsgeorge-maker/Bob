package schema

import (
	"fmt"
	"strings"

	"gitlab.com/gitlab-org/step-runner/proto"
)

// Reference is a reference to a step in either a Git repository or an OCI image
type Reference struct {
	Git *GitReference `yaml:"git,omitempty"`
	OCI *OCIReference `yaml:"oci,omitempty"`
}

func (r *Reference) compile() (*proto.Step_Reference, error) {
	switch {
	case r.Git != nil && r.OCI != nil:
		return nil, fmt.Errorf("compiling reference: git and oci are mutually exclusive")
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
