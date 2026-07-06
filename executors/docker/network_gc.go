package docker

import (
	"sync"

	"github.com/sirupsen/logrus"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/executors/docker/internal/networks"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/docker"
)

// networkGCRegistry owns the provider-level background network GCs. Unlike the
// per-job GC, these are not tied to any job: they run for the lifetime of the
// runner process and continuously reclaim networks leaked by jobs that failed
// before cleanup (OOM, daemon interruption, disk pressure, etc.).
//
// One GC is started per docker host. This only applies to fixed-host docker
// connections (plain "docker"/"docker-windows"); tunnel/machine executors reach
// ephemeral daemons that are only available while a job holds the connection, so
// they rely on the per-job GC instead (see createNetworksManager).
type networkGCRegistry struct {
	mu  sync.Mutex
	gcs map[string]*networks.GC
}

func newNetworkGCRegistry() *networkGCRegistry {
	return &networkGCRegistry{gcs: map[string]*networks.GC{}}
}

// ensure starts a background GC for the docker host in config if one is not
// already running. It is safe to call concurrently and on every Acquire.
func (r *networkGCRegistry) ensure(config *common.RunnerConfig) {
	if config == nil || config.Docker == nil {
		return
	}

	key := gcHostKey(config)

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.gcs[key]; ok {
		return
	}

	client, err := docker.New(config.Docker.Credentials)
	if err != nil {
		logrus.WithError(err).Warn("GC: failed to create docker client for background network GC")
		return
	}

	gc := networks.NewGC(client, networks.DefaultGCGracePeriod(), networks.DefaultGCInterval())
	gc.Start()
	r.gcs[key] = gc

	logrus.WithField("docker_host", key).Debug("GC: started background network GC")
}

// gcHostKey returns a stable key identifying the docker daemon a GC should watch.
// Configs pointing at the same host share a single GC; an empty host (local
// daemon resolved from the environment) collapses to one shared GC.
func gcHostKey(config *common.RunnerConfig) string {
	host := config.Docker.Host
	if host == "" {
		return "default"
	}
	return host
}
