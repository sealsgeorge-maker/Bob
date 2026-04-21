//go:build !integration

package kubernetes

import (
	"testing"

	"github.com/opencontainers/go-digest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExtractRegistry(t *testing.T) {
	tests := []struct {
		name     string
		image    string
		expected string
	}{
		{
			name:     "Official image without tag",
			image:    "redis",
			expected: "docker.io",
		},
		{
			name:     "Official image with tag",
			image:    "redis:7",
			expected: "docker.io",
		},
		{
			name:     "Docker Hub user image",
			image:    "library/redis:7",
			expected: "docker.io",
		},
		{
			name:     "Docker Hub org image",
			image:    "bitnami/redis:latest",
			expected: "docker.io",
		},
		{
			name:     "Custom registry",
			image:    "registry.gitlab.com/group/project:tag",
			expected: "registry.gitlab.com",
		},
		{
			name:     "Custom registry with port",
			image:    "registry.example.com:5000/image:tag",
			expected: "registry.example.com:5000",
		},
		{
			name:     "GCR",
			image:    "gcr.io/project/image:tag",
			expected: "gcr.io",
		},
		{
			name:     "ECR",
			image:    "123456789.dkr.ecr.us-east-1.amazonaws.com/image:tag",
			expected: "123456789.dkr.ecr.us-east-1.amazonaws.com",
		},
		{
			name:     "Localhost registry",
			image:    "localhost:5000/image:tag",
			expected: "localhost:5000",
		},
		{
			name:     "Image with digest",
			image:    "redis@sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
			expected: "docker.io",
		},
		{
			name:     "Registry image with digest",
			image:    "registry.gitlab.com/image@sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
			expected: "registry.gitlab.com",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := extractRegistry(tt.image)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestMatchesRegistry(t *testing.T) {
	// Note: authPath is pre-normalized by auth.convertToRegistryPath() which strips
	// protocols, path components, and converts index.docker.io to docker.io.
	// registry comes from reference.Domain() which returns normalized hostnames.
	tests := []struct {
		name     string
		authPath string
		registry string
		expected bool
	}{
		{
			name:     "Exact match",
			authPath: "registry.gitlab.com",
			registry: "registry.gitlab.com",
			expected: true,
		},
		{
			name:     "Docker Hub - both docker.io",
			authPath: "docker.io",
			registry: "docker.io",
			expected: true,
		},
		{
			name:     "Docker Hub aliases - registry-1 authPath",
			authPath: "registry-1.docker.io",
			registry: "docker.io",
			expected: true,
		},
		{
			name:     "Docker Hub aliases - registry-1 registry",
			authPath: "docker.io",
			registry: "registry-1.docker.io",
			expected: true,
		},
		{
			name:     "No match",
			authPath: "registry.gitlab.com",
			registry: "gcr.io",
			expected: false,
		},
		{
			name:     "Registry with port",
			authPath: "registry.example.com:5000",
			registry: "registry.example.com:5000",
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := matchesRegistry(tt.authPath, tt.registry)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestPinImageReference(t *testing.T) {
	const sha = "sha256:1ff6c18fbef2045af6b9c16bf034cc421a29027b800e4f9b68ae9b1cb3e9ae07"
	dgst := digest.Digest(sha)

	tests := []struct {
		name     string
		image    string
		expected string
	}{
		{
			name:     "Official image with tag",
			image:    "redis:7",
			expected: "docker.io/library/redis:7@" + sha,
		},
		{
			name:     "Official image without tag",
			image:    "redis",
			expected: "docker.io/library/redis@" + sha,
		},
		{
			name:     "Registry image with tag",
			image:    "registry.k8s.io/pause:3.5",
			expected: "registry.k8s.io/pause:3.5@" + sha,
		},
		{
			name:     "Registry image already digested is preserved",
			image:    "registry.k8s.io/pause@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			expected: "registry.k8s.io/pause@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		},
		{
			// Tag + digest: the caller has already pinned a specific
			// manifest, so we must not overwrite it with the digest we
			// happened to see, even if they differ.
			name:     "Tag and digest combined is preserved",
			image:    "redis:7@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			expected: "docker.io/library/redis:7@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		},
		{
			name:     "Registry with port",
			image:    "registry.example.com:5000/team/app:v1",
			expected: "registry.example.com:5000/team/app:v1@" + sha,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := pinImageReference(tt.image, dgst)
			require.NoError(t, err)
			assert.Equal(t, tt.expected, got)
		})
	}
}

func TestPinImageReference_InvalidReference(t *testing.T) {
	_, err := pinImageReference("???not a ref???", digest.Digest("sha256:1ff6c18fbef2045af6b9c16bf034cc421a29027b800e4f9b68ae9b1cb3e9ae07"))
	assert.Error(t, err)
}

func TestParseExposedPorts(t *testing.T) {
	tests := []struct {
		name     string
		ports    map[string]struct{}
		expected []int
	}{
		{
			name:     "Empty",
			ports:    map[string]struct{}{},
			expected: nil,
		},
		{
			name: "Single TCP port",
			ports: map[string]struct{}{
				"6379/tcp": {},
			},
			expected: []int{6379},
		},
		{
			name: "Multiple TCP ports",
			ports: map[string]struct{}{
				"6379/tcp": {},
				"6380/tcp": {},
			},
			expected: []int{6379, 6380},
		},
		{
			name: "UDP port excluded",
			ports: map[string]struct{}{
				"6379/tcp": {},
				"53/udp":   {},
			},
			expected: []int{6379},
		},
		{
			name: "Port without protocol",
			ports: map[string]struct{}{
				"8080": {},
			},
			expected: []int{8080},
		},
		{
			name: "Invalid port ignored",
			ports: map[string]struct{}{
				"invalid/tcp": {},
				"6379/tcp":    {},
			},
			expected: []int{6379},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := parseExposedPorts(tt.ports)
			assert.ElementsMatch(t, tt.expected, result)
		})
	}
}
