package networks

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/docker/docker/api/types/container"
	network "github.com/docker/docker/api/types/network"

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
	Resume(ctx context.Context, buildContainer *container.InspectResponse) error
}

type manager struct {
	logger  debugLogger
	client  docker.Client
	build   *common.Build
	labeler labels.Labeler

	networkMode  container.NetworkMode
	buildNetwork network.Inspect
	perBuild     bool
}

func NewManager(logger debugLogger, dockerClient docker.Client, build *common.Build, labeler labels.Labeler) Manager {
	return &manager{
		logger:  logger,
		client:  dockerClient,
		build:   build,
		labeler: labeler,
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
		network.CreateOptions{
			Labels:     m.labeler.Labels(map[string]string{}),
			EnableIPv6: &enableIPv6,
			Options:    networkOptionsFromConfig(m.build.Runner.Docker),
		},
	)
	if err != nil {
		return "", err
	}

	// Inspect the created network to save its details
	m.buildNetwork, err = m.client.NetworkInspect(ctx, networkResponse.ID)
	if err != nil {
		return "", err
	}

	m.networkMode = container.NetworkMode(networkName)
	m.perBuild = true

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

	m.logger.Debugln("Removing network: ", m.buildNetwork.ID)

	err := m.client.NetworkRemove(ctx, m.buildNetwork.ID)
	if err != nil {
		return fmt.Errorf("docker remove network %s: %w", m.buildNetwork.ID, err)
	}

	return nil
}

func (m *manager) Resume(ctx context.Context, buildContainer *container.InspectResponse) error {
	if buildContainer.HostConfig == nil {
		return errors.New("resume: build container has no host config")
	}
	mode := buildContainer.HostConfig.NetworkMode

	// On Windows, IsUserDefined() doesn't exclude "host" because IsHost()
	// always returns false there. We check IsHost() separately so resume
	// works correctly on both platforms.
	if !mode.IsUserDefined() || mode.IsHost() {
		m.networkMode = mode
		m.perBuild = false
		return nil
	}

	inspect, err := m.client.NetworkInspect(ctx, string(mode))
	if err != nil {
		if docker.IsErrNotFound(err) {
			return fmt.Errorf("resume: build network %q is missing on the VM", mode)
		}
		return fmt.Errorf("inspecting build network %q: %w", mode, err)
	}
	m.logger.Debugln("Adopting existing build network ", fmt.Sprintf("%s (id=%s)", mode, inspect.ID))
	m.buildNetwork = inspect
	m.networkMode = mode
	m.perBuild = true
	return nil
}
