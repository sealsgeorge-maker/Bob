package oci_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"
)

func TestParseInputs_RemoteImageReference(t *testing.T) {
	tests := []struct {
		name       string
		registry   string
		repository string
		tag        string
		expect     string
		expectErr  string
	}{
		{
			name:       "registry, repository, and tag",
			registry:   "registry.gitlab.com",
			repository: "group/project",
			tag:        "1.0.0",
			expect:     "registry.gitlab.com/group/project:1.0.0",
		},
		{
			name:       "removes extra slashes",
			registry:   "registry.gitlab.com//",
			repository: "/group/project/",
			tag:        "latest",
			expect:     "registry.gitlab.com/group/project:latest",
		},
		{
			name:       "registry with port",
			registry:   "registry.gitlab.com:8080",
			repository: "project",
			tag:        "latest",
			expect:     "registry.gitlab.com:8080/project:latest",
		},
		{
			name:       "invalid registry",
			registry:   "registry.gitlab.com/!",
			repository: "project",
			tag:        "latest",
			expectErr:  "could not parse reference: registry.gitlab.com/!/project:latest",
		},
		{
			name:       "invalid tag",
			registry:   "registry.gitlab.com",
			repository: "project",
			tag:        "!err!",
			expectErr:  "could not parse reference: registry.gitlab.com/project:!err!",
		},
		{
			name:       "registry, repository, and digest",
			registry:   "registry.gitlab.com",
			repository: "project",
			tag:        "sha256:f271d3fd90442470614813bd422ad3c1a8286e79904ba4faeca94a3fd0fb5b24",
			expect:     "registry.gitlab.com/project@sha256:f271d3fd90442470614813bd422ad3c1a8286e79904ba4faeca94a3fd0fb5b24",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ref, err := oci.ParseNamedReference(test.registry, test.repository, test.tag)

			if test.expectErr == "" {
				require.NoError(t, err)
				require.Equal(t, test.expect, ref.String())
			} else {
				require.Error(t, err)
				require.Contains(t, err.Error(), test.expectErr)
			}
		})
	}
}
