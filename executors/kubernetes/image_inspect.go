package kubernetes

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/containers/image/v5/docker"
	"github.com/containers/image/v5/docker/reference"
	"github.com/containers/image/v5/image"
	"github.com/containers/image/v5/types"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/docker/auth"
)

const (
	defaultRegistry     = "docker.io"
	registryOneDockerIO = "registry-1.docker.io"
)

// imageInspector provides functionality to inspect container images and extract metadata
// such as exposed ports. This is used for health checking services when ports aren't
// explicitly defined in the job configuration.
//
// TODO: Consider caching image inspection results to avoid delaying job scheduling.
// This could be done at the runner level with a TTL-based cache keyed by image name.
type imageInspector struct {
	authConfigs auth.RegistryInfos
	os          string
	arch        string
}

func newImageInspector(authConfigs auth.RegistryInfos, os, arch string) *imageInspector {
	if os == "" {
		os = "linux"
	}
	if arch == "" {
		arch = "amd64"
	}
	return &imageInspector{
		authConfigs: authConfigs,
		os:          os,
		arch:        arch,
	}
}

// GetExposedPorts inspects a container image and returns its exposed TCP ports.
// It connects to the registry, fetches the image config, and extracts the EXPOSE directives.
func (i *imageInspector) GetExposedPorts(ctx context.Context, imageName string) ([]int, error) {
	ref, err := docker.ParseReference("//" + imageName)
	if err != nil {
		return nil, fmt.Errorf("parsing image reference %q: %w", imageName, err)
	}

	sys := i.buildSystemContext(imageName)

	src, err := ref.NewImageSource(ctx, sys)
	if err != nil {
		return nil, fmt.Errorf("creating image source for %q: %w", imageName, err)
	}
	defer src.Close()

	img, err := image.FromUnparsedImage(ctx, sys, image.UnparsedInstance(src, nil))
	if err != nil {
		return nil, fmt.Errorf("parsing image %q: %w", imageName, err)
	}

	config, err := img.OCIConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("getting OCI config for %q: %w", imageName, err)
	}

	return parseExposedPorts(config.Config.ExposedPorts), nil
}

func (i *imageInspector) buildSystemContext(imageName string) *types.SystemContext {
	sys := &types.SystemContext{
		ArchitectureChoice: i.arch,
		OSChoice:           i.os,
	}

	// Find matching auth config for this image's registry
	registry := extractRegistry(imageName)
	for _, authInfo := range i.authConfigs {
		if matchesRegistry(authInfo.Path, registry) {
			sys.DockerAuthConfig = &types.DockerAuthConfig{
				Username: authInfo.AuthConfig.Username,
				Password: authInfo.AuthConfig.Password,
			}
			break
		}
	}

	return sys
}

// extractRegistry extracts the registry hostname from an image name.
// For images without explicit registry (e.g., "redis:7"), returns "docker.io".
// Uses the containers/image library to ensure consistent behavior with skopeo.
func extractRegistry(imageName string) string {
	named, err := reference.ParseNormalizedNamed(imageName)
	if err != nil {
		return defaultRegistry
	}
	return reference.Domain(named)
}

// matchesRegistry checks if an auth config path matches a registry.
// The authPath is already normalized by auth.convertToRegistryPath() which strips
// protocols and path components, and normalizes index.docker.io to docker.io.
// The registry comes from reference.Domain() which returns normalized hostnames.
func matchesRegistry(authPath, registry string) bool {
	if authPath == registry {
		return true
	}

	// Handle registry-1.docker.io which isn't normalized by convertToRegistryPath
	authIsDockerHub := authPath == defaultRegistry || authPath == registryOneDockerIO
	registryIsDockerHub := registry == defaultRegistry || registry == registryOneDockerIO
	return authIsDockerHub && registryIsDockerHub
}

// parseExposedPorts extracts TCP port numbers from OCI exposed ports map.
// The map keys are in format "6379/tcp" or "6379".
func parseExposedPorts(exposedPorts map[string]struct{}) []int {
	var ports []int
	for portSpec := range exposedPorts {
		// Format is "port/protocol" or just "port"
		portStr := portSpec
		if idx := strings.Index(portSpec, "/"); idx != -1 {
			protocol := portSpec[idx+1:]
			// Only include TCP ports
			if !strings.EqualFold(protocol, "tcp") {
				continue
			}
			portStr = portSpec[:idx]
		}

		port, err := strconv.Atoi(portStr)
		if err != nil {
			continue
		}
		ports = append(ports, port)
	}
	return ports
}

// getAuthConfigs resolves all available authentication configurations for container registries.
func getAuthConfigs(build *common.Build, logger auth.Logger) (auth.RegistryInfos, error) {
	return auth.Resolver{}.AllConfigs(
		build.GetDockerAuthConfig(),
		"", // username - empty to use current user's home dir
		build.Credentials,
		logger,
	)
}
