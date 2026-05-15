//go:build !integration

package commands

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

func TestParseClearDockerCacheFilters(t *testing.T) {
	cases := []struct {
		name    string
		input   []string
		wantErr bool
		check   func(t *testing.T, args filters.Args)
	}{
		{
			name:  "default label filter splits on first equals",
			input: []string{"label=com.gitlab.gitlab-runner.managed=true"},
			check: func(t *testing.T, args filters.Args) {
				require.ElementsMatch(t, []string{"com.gitlab.gitlab-runner.managed=true"}, args.Get("label"))
			},
		},
		{
			name:  "multiple filters",
			input: []string{"label=a=1", "until=24h"},
			check: func(t *testing.T, args filters.Args) {
				assert.ElementsMatch(t, []string{"a=1"}, args.Get("label"))
				assert.ElementsMatch(t, []string{"24h"}, args.Get("until"))
			},
		},
		{
			name:  "empty and whitespace entries are ignored",
			input: []string{"", "  ", "label=foo"},
			check: func(t *testing.T, args filters.Args) {
				assert.ElementsMatch(t, []string{"foo"}, args.Get("label"))
			},
		},
		{
			name:    "missing equals returns error",
			input:   []string{"badfilter"},
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args, err := parseClearDockerCacheFilters(tc.input)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			tc.check(t, args)
		})
	}
}

func TestDockerHostsFromConfig(t *testing.T) {
	const (
		podmanSocket = "unix:///run/user/1000/podman/podman.sock"
		customSocket = "unix:///var/run/custom.sock"
	)

	t.Run("nil config", func(t *testing.T) {
		assert.Nil(t, dockerHostsFromConfig(nil))
	})

	t.Run("skips non-docker executors", func(t *testing.T) {
		cfg := &common.Config{
			Runners: []*common.RunnerConfig{
				{RunnerSettings: common.RunnerSettings{Executor: "shell"}},
				{RunnerSettings: common.RunnerSettings{Executor: "kubernetes"}},
			},
		}
		assert.Empty(t, dockerHostsFromConfig(cfg))
	})

	t.Run("docker runner without explicit host falls back to default", func(t *testing.T) {
		cfg := &common.Config{
			Runners: []*common.RunnerConfig{
				{RunnerSettings: common.RunnerSettings{
					Executor: "docker",
					Docker:   &common.DockerConfig{},
				}},
			},
		}
		assert.Equal(t, []string{client.DefaultDockerHost}, dockerHostsFromConfig(cfg))
	})

	t.Run("dedupes hosts across runners", func(t *testing.T) {
		dc := func(host string) *common.DockerConfig {
			cfg := &common.DockerConfig{}
			cfg.Host = host
			return cfg
		}
		cfg := &common.Config{
			Runners: []*common.RunnerConfig{
				{RunnerSettings: common.RunnerSettings{Executor: "docker", Docker: dc(podmanSocket)}},
				{RunnerSettings: common.RunnerSettings{Executor: "docker-autoscaler", Docker: dc(podmanSocket)}},
				{RunnerSettings: common.RunnerSettings{Executor: "docker+machine", Docker: dc(customSocket)}},
			},
		}
		assert.Equal(t, []string{podmanSocket, customSocket}, dockerHostsFromConfig(cfg))
	})

	t.Run("ignores nil runner entries", func(t *testing.T) {
		cfg := &common.Config{Runners: []*common.RunnerConfig{nil}}
		assert.Empty(t, dockerHostsFromConfig(cfg))
	})
}

func TestResolveHosts_FromConfigFile(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.toml")

	const podmanSocket = "unix:///run/user/162800043/podman/podman.sock"
	configContent := `concurrent = 1

[[runners]]
  name = "podman-runner"
  url = "https://example.com"
  token = "abc"
  executor = "docker"
  [runners.docker]
    host = "` + podmanSocket + `"
    image = "alpine:latest"
`
	require.NoError(t, os.WriteFile(configPath, []byte(configContent), 0o600))

	cmd := &ClearDockerCacheCommand{ConfigFile: configPath}
	assert.Equal(t, []string{podmanSocket}, cmd.resolveHosts())
}

func TestResolveHosts_ExplicitHostBypassesConfig(t *testing.T) {
	cmd := &ClearDockerCacheCommand{
		ConfigFile: "/nonexistent/config.toml",
		Host:       "unix:///custom.sock",
	}
	assert.Equal(t, []string{"unix:///custom.sock"}, cmd.resolveHosts())
}

func TestResolveHosts_FallsBackToDefaultWhenConfigMissing(t *testing.T) {
	cmd := &ClearDockerCacheCommand{ConfigFile: "/nonexistent/config.toml"}
	assert.Equal(t, []string{client.DefaultDockerHost}, cmd.resolveHosts())
}
