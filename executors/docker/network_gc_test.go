//go:build !integration

package docker

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/docker"
)

func dockerConfigWithHost(host string) *common.RunnerConfig {
	cfg := &common.RunnerConfig{}
	cfg.Docker = &common.DockerConfig{Credentials: docker.Credentials{Host: host}}
	return cfg
}

func closeRegistry(t *testing.T, r *networkGCRegistry) {
	t.Cleanup(func() {
		for _, gc := range r.gcs {
			gc.Close()
		}
	})
}

func TestNetworkGCRegistry_EnsureIsIdempotentPerHost(t *testing.T) {
	r := newNetworkGCRegistry()
	closeRegistry(t, r)

	cfg := dockerConfigWithHost("tcp://10.0.0.1:2375")
	r.ensure(cfg)
	r.ensure(cfg)

	assert.Len(t, r.gcs, 1, "a repeated host must reuse the same GC")
}

func TestNetworkGCRegistry_EnsureStartsOnePerHost(t *testing.T) {
	r := newNetworkGCRegistry()
	closeRegistry(t, r)

	r.ensure(dockerConfigWithHost("tcp://10.0.0.1:2375"))
	r.ensure(dockerConfigWithHost("tcp://10.0.0.2:2375"))

	assert.Len(t, r.gcs, 2, "distinct hosts must each get their own GC")
}

func TestNetworkGCRegistry_EmptyHostSharesDefault(t *testing.T) {
	r := newNetworkGCRegistry()
	closeRegistry(t, r)

	r.ensure(dockerConfigWithHost(""))
	r.ensure(dockerConfigWithHost(""))

	_, ok := r.gcs["default"]
	assert.True(t, ok, "empty host must collapse to the shared default GC")
	assert.Len(t, r.gcs, 1)
}

func TestNetworkGCRegistry_EnsureNilConfigIsNoOp(t *testing.T) {
	r := newNetworkGCRegistry()
	closeRegistry(t, r)

	assert.NotPanics(t, func() {
		r.ensure(nil)
		r.ensure(&common.RunnerConfig{}) // nil Docker
	})
	assert.Empty(t, r.gcs)
}
