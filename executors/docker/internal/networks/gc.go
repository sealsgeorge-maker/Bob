package networks

import (
	"context"
	"sync"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	network "github.com/docker/docker/api/types/network"
	dockerclient "github.com/docker/docker/client"
	"github.com/sirupsen/logrus"

	"gitlab.com/gitlab-org/gitlab-runner/helpers/docker"
)

const (
	// defaultGCGracePeriod is how long a managed network must have existed before
	// the GC considers it orphaned. It protects networks belonging to jobs that
	// are still preparing (created but not yet fully wired up).
	defaultGCGracePeriod = 2 * time.Minute
	// defaultGCInterval is how often the GC scans for orphaned networks.
	defaultGCInterval = 1 * time.Minute
	// gcCycleTimeout bounds a single GC pass so a hung docker daemon cannot block
	// the GC goroutine indefinitely.
	gcCycleTimeout = 30 * time.Second
)

func DefaultGCGracePeriod() time.Duration { return defaultGCGracePeriod }

func DefaultGCInterval() time.Duration { return defaultGCInterval }

type GC struct {
	client      docker.Client
	gracePeriod time.Duration
	interval    time.Duration

	cancel context.CancelFunc
	stop   sync.Once
}

// NewGC returns a GC that prunes orphaned managed networks over client. Start
// must be called to begin the background loop.
func NewGC(client docker.Client, gracePeriod, interval time.Duration) *GC {
	return &GC{
		client:      client,
		gracePeriod: gracePeriod,
		interval:    interval,
	}
}

func (g *GC) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	g.cancel = cancel
	go g.run(ctx)
}

func (g *GC) Close() {
	g.stop.Do(func() {
		if g.cancel != nil {
			g.cancel()
		}
	})
}

func (g *GC) run(ctx context.Context) {
	ticker := time.NewTicker(g.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			g.runCycle(ctx)
		}
	}
}

// runCycle runs a single GC pass with a bounded timeout. A panic in the GC (e.g.
// from a docker connection that was torn down underneath it) must never crash the
// runner process, which is shared by all concurrent jobs, so it is recovered here.
func (g *GC) runCycle(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			logrus.WithField("panic", r).Error("GC: recovered from panic while pruning orphaned networks")
		}
	}()

	cycleCtx, cancel := context.WithTimeout(ctx, gcCycleTimeout)
	defer cancel()
	g.pruneOrphanedNetworks(cycleCtx)
}

func (g *GC) pruneOrphanedNetworks(ctx context.Context) {
	logrus.Debugln("GC: pruning orphaned networks")
	if g.client == nil {
		return
	}

	f := filters.NewArgs()
	f.Add("label", "com.gitlab.gitlab-runner.managed=true")

	networks, err := g.client.NetworkList(ctx, network.ListOptions{Filters: f})
	if err != nil {
		if dockerclient.IsErrConnectionFailed(err) {
			logrus.WithError(err).Debug("GC: docker daemon unavailable, will retry later")
		} else {
			logrus.WithError(err).Warn("GC: failed to list managed networks")
		}
		return
	}

	for _, net := range networks {
		inspected, err := g.client.NetworkInspect(ctx, net.ID)
		if err != nil {
			if dockerclient.IsErrConnectionFailed(err) {
				logrus.WithField("network_id", net.ID).WithError(err).Debug("GC: docker daemon unavailable, will retry later")
				return
			}
			logrus.WithField("network_id", net.ID).WithError(err).Warn("GC: failed to inspect network")
			continue
		}

		if time.Since(inspected.Created) < g.gracePeriod {
			continue
		}

		if len(inspected.Containers) > 0 {
			if !g.removeStoppedContainers(ctx, net.ID, inspected) {
				continue
			}
		}

		if err := g.client.NetworkRemove(ctx, net.ID); err != nil {
			if dockerclient.IsErrConnectionFailed(err) {
				logrus.WithField("network_id", net.ID).WithError(err).Debug("GC: docker daemon unavailable, will retry later")
				return
			}
			logrus.WithField("network_id", net.ID).WithError(err).Warn("GC: failed to remove orphaned network")
			continue
		}
		logrus.WithFields(logrus.Fields{
			"network_id":   net.ID,
			"network_name": net.Name,
			"job_id":       inspected.Labels["com.gitlab.gitlab-runner.job.id"],
		}).Info("GC: removed orphaned network")
	}
}

// removeStoppedContainers removes all containers connected to the network,
// provided none are running. Returns true if the network is now clear for removal.
func (g *GC) removeStoppedContainers(ctx context.Context, networkID string, netInspect network.Inspect) bool {
	var toRemove []string
	for containerID := range netInspect.Containers {
		c, err := g.client.ContainerInspect(ctx, containerID)
		if err != nil {
			if dockerclient.IsErrConnectionFailed(err) {
				logrus.WithFields(logrus.Fields{"network_id": networkID, "container_id": containerID}).
					WithError(err).Debug("GC: docker daemon unavailable, will retry later")
				return false
			}
			// Container already gone; nothing to remove.
			continue
		}
		if c.ContainerJSONBase != nil && c.ContainerJSONBase.State != nil && c.ContainerJSONBase.State.Running {
			return false
		}
		toRemove = append(toRemove, containerID)
	}

	for _, containerID := range toRemove {
		if err := g.client.ContainerRemove(ctx, containerID, container.RemoveOptions{}); err != nil {
			if dockerclient.IsErrConnectionFailed(err) {
				logrus.WithFields(logrus.Fields{"network_id": networkID, "container_id": containerID}).
					WithError(err).Debug("GC: docker daemon unavailable, will retry later")
				return false
			}
			logrus.WithFields(logrus.Fields{"network_id": networkID, "container_id": containerID}).
				WithError(err).Warn("GC: failed to remove stopped container from orphaned network")
			return false
		}
		logrus.WithFields(logrus.Fields{"network_id": networkID, "container_id": containerID}).
			Debug("GC: removed stopped container from orphaned network")
	}
	return true
}
