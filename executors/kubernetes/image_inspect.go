package kubernetes

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/containers/image/v5/docker"
	"github.com/containers/image/v5/docker/reference"
	"github.com/containers/image/v5/image"
	"github.com/containers/image/v5/manifest"
	"github.com/containers/image/v5/types"
	"github.com/opencontainers/go-digest"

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

// InspectResult contains the information extracted from a container image by Inspect.
type InspectResult struct {
	// Ports are the exposed TCP ports discovered from the image's EXPOSE directives.
	Ports []int
	// PinnedReference is the image reference pinned to the exact manifest digest
	// that was inspected, e.g. "redis:7@sha256:abc...". Callers should use this
	// reference (instead of the original one) when starting a container so that
	// Kubernetes pulls the exact same image that was inspected, avoiding any
	// time-of-check / time-of-use discrepancy caused by a tag being repointed
	// between the inspection and the pull.
	PinnedReference string
}

// Inspect inspects a container image and returns its exposed TCP ports together
// with a reference pinned to the manifest digest that was inspected.
//
// Pinning the digest is critical for consistency between what gitlab-runner
// sees and what Kubernetes ends up running: a tag such as `:latest` (or any
// mutable tag) could be repointed between the moment we fetch the image's
// exposed ports and the moment the kubelet pulls the image. By inspecting once
// here and rewriting the image reference to `name@sha256:<digest>`, the
// kubelet is forced to pull the exact same image we inspected.
func (i *imageInspector) Inspect(ctx context.Context, imageName string) (*InspectResult, error) {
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

	// Fetch the raw manifest first so we can compute its digest. This is the
	// same digest the registry (and therefore the kubelet on pull) will
	// resolve the tag to, so pinning it makes the subsequent kubelet pull
	// deterministic.
	rawManifest, _, err := src.GetManifest(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("fetching manifest for %q: %w", imageName, err)
	}
	manifestDigest, err := manifest.Digest(rawManifest)
	if err != nil {
		return nil, fmt.Errorf("computing manifest digest for %q: %w", imageName, err)
	}

	img, err := image.FromUnparsedImage(ctx, sys, image.UnparsedInstance(src, nil))
	if err != nil {
		return nil, fmt.Errorf("parsing image %q: %w", imageName, err)
	}

	config, err := img.OCIConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("getting OCI config for %q: %w", imageName, err)
	}

	pinned, err := pinImageReference(imageName, manifestDigest)
	if err != nil {
		return nil, fmt.Errorf("pinning digest for %q: %w", imageName, err)
	}

	return &InspectResult{
		Ports:           parseExposedPorts(config.Config.ExposedPorts),
		PinnedReference: pinned,
	}, nil
}

// pinImageReference rewrites imageName so that it carries the given manifest
// digest. If the reference already has a digest it is returned unchanged (after
// normalization). Examples:
//
//	redis:7                 -> docker.io/library/redis:7@sha256:...
//	registry.k8s.io/pause:3.5 -> registry.k8s.io/pause:3.5@sha256:...
//	foo@sha256:abc...       -> foo@sha256:abc... (unchanged)
func pinImageReference(imageName string, dgst digest.Digest) (string, error) {
	named, err := reference.ParseNormalizedNamed(imageName)
	if err != nil {
		return "", err
	}

	// If the reference is already digested, trust the caller's pin and do not
	// override it.
	if _, ok := named.(reference.Digested); ok {
		return named.String(), nil
	}

	digested, err := reference.WithDigest(named, dgst)
	if err != nil {
		return "", err
	}
	return digested.String(), nil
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
