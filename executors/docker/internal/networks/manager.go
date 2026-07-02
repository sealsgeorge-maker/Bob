package networks

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	network "github.com/docker/docker/api/types/network"
	"github.com/sirupsen/logrus"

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
}

type manager struct {
	logger   debugLogger
	client   docker.Client
	gcCancel context.CancelFunc
	build    *common.Build
	labeler  labels.Labeler

	networkMode  container.NetworkMode
	buildNetwork network.Inspect
	perBuild     bool
}

func NewManager(logger debugLogger, dockerClient docker.Client, build *common.Build, labeler labels.Labeler) Manager {
	gcCtx, gcCancel := context.WithCancel(context.Background())
	m := &manager{
		logger:   logger,
		client:   dockerClient,
		build:    build,
		labeler:  labeler,
		gcCancel: gcCancel,
	}
	go m.runNetworkGC(gcCtx, 2*time.Minute, 5*time.Minute)
	return m
}

func (m *manager) runNetworkGC(ctx context.Context, gracePeriod time.Duration, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.pruneOrphanedNetworks(ctx, gracePeriod)
		}
	}
}

func (m *manager) pruneOrphanedNetworks(ctx context.Context, gracePeriod time.Duration) {
	networks, err := m.client.NetworkList(ctx, network.ListOptions{
		Filters: filters.NewArgs(
			filters.Arg("label", "com.gitlab.gitlab-runner.managed=true"),
		),
	})
	if err != nil {
		logrus.WithError(err).Warn("GC: failed to list managed networks")
		return
	}

	for _, net := range networks {
		createdAt, err := time.Parse(time.RFC3339, net.Labels["com.gitlab.gitlab-runner.created-at"])
		if err != nil || time.Since(createdAt) < gracePeriod {
			continue // skip networks within grace period
		}
		if len(net.Containers) > 0 {
			continue // skip networks with active containers
		}
		if err := m.client.NetworkRemove(ctx, net.ID); err != nil {
			logrus.WithField("network_id", net.ID).WithError(err).Warn("GC: failed to remove orphaned network")
		} else {
			logrus.WithField("network_id", net.ID).Info("GC: removed orphaned network")
		}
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
	m.buildNetwork = network.Inspect{ID: networkResponse.ID}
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

	m.gcCancel()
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
