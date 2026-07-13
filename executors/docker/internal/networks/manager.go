package networks

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/moby/moby/api/types/container"
	network "github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/executors/docker/internal/labels"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/docker"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
)

var errBuildNetworkExists = errors.New("build network is not empty")

type Manager interface {
	Create(ctx context.Context, networkMode string, enableIPv6 bool) (container.NetworkMode, error)
	Inspect(ctx context.Context) (network.Inspect, error)
	Cleanup(ctx context.Context) error
	// Adopt takes ownership of an existing network from a previously suspended
	// build. User-defined networks are inspected to verify they still exist;
	// built-in modes (bridge, none, default, etc.) are recorded as-is.
	Adopt(ctx context.Context, networkMode container.NetworkMode) error
	// Close stops the per-job network GC goroutine (if any) without removing any
	// networks. It must be called when the manager's docker connection is being
	// torn down (including for suspended builds, where Cleanup is skipped) so the
	// GC does not outlive the connection it depends on.
	Close()
}

type manager struct {
	logger  debugLogger
	client  docker.Client
	gc      *GC
	build   *common.Build
	labeler labels.Labeler

	networkMode  container.NetworkMode
	buildNetwork network.Inspect
	perBuild     bool
}

// NewManager creates a network Manager. When enableGC is true, a per-job
// background GC is started over dockerClient to reclaim networks leaked by
// previous jobs on the same (job-scoped) docker connection — e.g. autoscaler or
// docker+machine daemons that are only reachable while a job holds the tunnel.
// For fixed-host docker connections the GC is owned by the provider instead, so
// callers pass enableGC=false.
func NewManager(logger debugLogger, dockerClient docker.Client, build *common.Build, labeler labels.Labeler, enableGC bool) Manager {
	m := &manager{
		logger:  logger,
		client:  dockerClient,
		build:   build,
		labeler: labeler,
	}
	if enableGC && dockerClient != nil {
		m.gc = NewGC(dockerClient, defaultGCGracePeriod, defaultGCInterval)
		m.gc.Start()
	}
	return m
}

// Close stops the per-job GC goroutine, if one was started. It is safe to call
// multiple times and from multiple goroutines.
func (m *manager) Close() {
	if m.gc != nil {
		m.gc.Close()
	}
}

func (m *manager) Create(ctx context.Context, networkMode string, enableIPv6 bool) (container.NetworkMode, error) {
	m.networkMode = container.NetworkMode(networkMode)
	m.perBuild = false

	if networkMode != "" {
		return m.networkMode, nil
	}

	if !m.build.IsFeatureFlagOn(featureflags.NetworkPerBuild) {
		return m.networkMode, nil
	}

	if m.buildNetwork.ID != "" {
		return "", errBuildNetworkExists
	}

	networkName := m.build.GetNetworkName()

	m.logger.Debugln("Creating build network ", networkName)

	networkResponse, err := m.client.NetworkCreate(
		ctx,
		networkName,
		client.NetworkCreateOptions{
			Labels: m.labeler.Labels(map[string]string{
				"com.gitlab.gitlab-runner.managed":    "true",
				"com.gitlab.gitlab-runner.created-at": time.Now().UTC().Format(time.RFC3339),
			}),
			EnableIPv6: &enableIPv6,
			Options:    networkOptionsFromConfig(m.build.Runner.Docker),
		},
	)
	if err != nil {
		return "", err
	}

	// Store network ID and mark as per-build immediately after creation so
	// Cleanup can remove the network even if the inspect below fails.
	m.buildNetwork = network.Inspect{Network: network.Network{ID: networkResponse.ID}}
	m.networkMode = container.NetworkMode(networkName)
	m.perBuild = true

	// Inspect the created network to save its full details
	inspected, err := m.client.NetworkInspect(ctx, networkResponse.ID)
	if err != nil {
		return "", err
	}
	m.buildNetwork = inspected

	return m.networkMode, nil
}

func networkOptionsFromConfig(config *common.DockerConfig) map[string]string {
	networkOptions := make(map[string]string)
	if config != nil && config.NetworkMTU != 0 {
		networkOptions["com.docker.network.driver.mtu"] = strconv.Itoa(config.NetworkMTU)
	}

	return networkOptions
}

func (m *manager) Inspect(ctx context.Context) (network.Inspect, error) {
	if !m.perBuild {
		return network.Inspect{}, nil
	}

	m.logger.Debugln("Inspect docker network: ", m.buildNetwork.ID)

	return m.client.NetworkInspect(ctx, m.buildNetwork.ID)
}

func (m *manager) Cleanup(ctx context.Context) error {
	if !m.build.IsFeatureFlagOn(featureflags.NetworkPerBuild) {
		return nil
	}

	if !m.perBuild {
		return nil
	}

	// Stop the per-job GC (if any) unconditionally: it shares this build's docker
	// connection, which is torn down right after Cleanup, so it cannot be used to
	// retry a failed removal. Orphaned networks left behind here are reclaimed by a
	// later job's GC (or the provider-level GC) instead.
	m.Close()

	m.logger.Debugln("Removing network: ", m.buildNetwork.ID)

	err := m.client.NetworkRemove(ctx, m.buildNetwork.ID)
	if err != nil {
		return fmt.Errorf("docker remove network %s: %w", m.buildNetwork.ID, err)
	}

	return nil
}

func (m *manager) Adopt(ctx context.Context, mode container.NetworkMode) error {
	// On Windows, IsHost() always returns false and IsUserDefined() does
	// not exclude "host". In practice, Windows containers cannot use host networking.
	if !mode.IsUserDefined() {
		m.networkMode = mode
		m.perBuild = false
		return nil
	}

	inspect, err := m.client.NetworkInspect(ctx, string(mode))
	if err != nil {
		return fmt.Errorf("build network %s not found: %w", mode, err)
	}
	m.buildNetwork = inspect
	m.networkMode = mode
	m.perBuild = true
	return nil
}
