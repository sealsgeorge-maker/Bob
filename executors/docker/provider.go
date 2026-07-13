package docker

import (
	"strings"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/executors"
)

type executorData struct {
	ContainerName string
}

func (d *executorData) LogFields() map[string]string {
	if d.ContainerName == "" {
		return nil
	}
	return map[string]string{"container_name": strings.TrimPrefix(d.ContainerName, "/")}
}

type executorProvider struct {
	executors.DefaultExecutorProvider

	// networkGC runs a background network GC per docker host. It is a pointer so
	// the value-receiver copies of executorProvider share a single registry.
	networkGC *networkGCRegistry
}

func (p executorProvider) Acquire(config *common.RunnerConfig) (common.ExecutorData, error) {
	// Start (once per docker host) the background network GC that reclaims
	// networks leaked by jobs which failed before cleanup. This provider's Acquire
	// only runs for fixed-host docker executors; autoscaler/machine override
	// Acquire and rely on the per-job GC instead.
	if p.networkGC != nil {
		p.networkGC.ensure(config)
	}
	return &executorData{}, nil
}
