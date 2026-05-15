//go:build !integration

package commands

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/volume"
	"github.com/docker/docker/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli"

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
				values := args.Get("label")
				require.ElementsMatch(t, []string{"com.gitlab.gitlab-runner.managed=true"}, values)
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

func TestCollectDockerHosts(t *testing.T) {
	const (
		podmanSocket = "unix:///run/user/1000/podman/podman.sock"
		customSocket = "unix:///var/run/custom.sock"
	)

	t.Run("nil config", func(t *testing.T) {
		assert.Nil(t, collectDockerHosts(nil))
	})

	t.Run("skips non-docker executors", func(t *testing.T) {
		cfg := &common.Config{
			Runners: []*common.RunnerConfig{
				{RunnerSettings: common.RunnerSettings{Executor: "shell"}},
				{RunnerSettings: common.RunnerSettings{Executor: "kubernetes"}},
			},
		}
		assert.Empty(t, collectDockerHosts(cfg))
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
		assert.Equal(t, []string{client.DefaultDockerHost}, collectDockerHosts(cfg))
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
		assert.Equal(t, []string{podmanSocket, customSocket}, collectDockerHosts(cfg))
	})

	t.Run("ignores nil runner entries", func(t *testing.T) {
		cfg := &common.Config{Runners: []*common.RunnerConfig{nil}}
		assert.Empty(t, collectDockerHosts(cfg))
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

func TestResolveAction(t *testing.T) {
	cases := []struct {
		name     string
		flag     string
		argv     []string
		expected string
	}{
		{name: "default when nothing set", expected: clearDockerCacheActionPruneVolumes},
		{name: "positional arg used", argv: []string{"prune"}, expected: "prune"},
		{name: "flag wins over positional", flag: "space", argv: []string{"prune"}, expected: "space"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fs := flag.NewFlagSet("", flag.ExitOnError)
			require.NoError(t, fs.Parse(tc.argv))
			ctx := cli.NewContext(cli.NewApp(), fs, nil)
			cmd := &ClearDockerCacheCommand{Action: tc.flag}
			assert.Equal(t, tc.expected, cmd.resolveAction(ctx))
		})
	}
}

type fakeDockerClient struct {
	containers container.PruneReport
	networks   network.PruneReport
	images     image.PruneReport
	volumes    volume.PruneReport
	usage      types.DiskUsage

	containersCalled bool
	networksCalled   bool
	imagesCalled     bool
	volumesCalled    bool
	usageCalled      bool

	containersErr error
	networksErr   error
	imagesErr     error
	volumesErr    error
	usageErr      error

	closed bool
}

func (f *fakeDockerClient) ContainersPrune(_ context.Context, _ filters.Args) (container.PruneReport, error) {
	f.containersCalled = true
	return f.containers, f.containersErr
}

func (f *fakeDockerClient) NetworksPrune(_ context.Context, _ filters.Args) (network.PruneReport, error) {
	f.networksCalled = true
	return f.networks, f.networksErr
}

func (f *fakeDockerClient) ImagesPrune(_ context.Context, _ filters.Args) (image.PruneReport, error) {
	f.imagesCalled = true
	return f.images, f.imagesErr
}

func (f *fakeDockerClient) VolumesPrune(_ context.Context, _ filters.Args) (volume.PruneReport, error) {
	f.volumesCalled = true
	return f.volumes, f.volumesErr
}

func (f *fakeDockerClient) DiskUsage(_ context.Context, _ types.DiskUsageOptions) (types.DiskUsage, error) {
	f.usageCalled = true
	return f.usage, f.usageErr
}

func (f *fakeDockerClient) Close() error {
	f.closed = true
	return nil
}

func TestPruneCache_PruneOnly_SkipsVolumes(t *testing.T) {
	fake := &fakeDockerClient{
		containers: container.PruneReport{ContainersDeleted: []string{"abc"}, SpaceReclaimed: 1024},
		images:     image.PruneReport{SpaceReclaimed: 2048},
	}
	var buf bytes.Buffer

	err := pruneCache(context.Background(), fake, filters.NewArgs(), false, &buf)
	require.NoError(t, err)

	assert.True(t, fake.containersCalled)
	assert.True(t, fake.networksCalled)
	assert.True(t, fake.imagesCalled)
	assert.False(t, fake.volumesCalled, "prune action must not touch volumes")

	assert.Contains(t, buf.String(), "Containers deleted: 1")
	assert.NotContains(t, buf.String(), "Volumes deleted")
}

func TestPruneCache_PruneVolumes_IncludesVolumes(t *testing.T) {
	fake := &fakeDockerClient{
		volumes: volume.PruneReport{VolumesDeleted: []string{"v1", "v2"}, SpaceReclaimed: 4096},
	}
	var buf bytes.Buffer

	err := pruneCache(context.Background(), fake, filters.NewArgs(), true, &buf)
	require.NoError(t, err)
	assert.True(t, fake.volumesCalled)
	assert.Contains(t, buf.String(), "Volumes deleted:    2")
}

func TestPruneCache_PropagatesContainerError(t *testing.T) {
	fake := &fakeDockerClient{containersErr: errors.New("boom")}
	err := pruneCache(context.Background(), fake, filters.NewArgs(), false, io.Discard)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "containers prune")
}

func TestRunClearDockerCacheAction_UnknownActionFails(t *testing.T) {
	restore := stubDockerClient(t, &fakeDockerClient{})
	defer restore()

	err := runClearDockerCacheAction("nope", "unix:///tmp/x", filters.NewArgs(), io.Discard)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown action")
}

func TestRunClearDockerCacheAction_Space(t *testing.T) {
	fake := &fakeDockerClient{}
	restore := stubDockerClient(t, fake)
	defer restore()

	var buf bytes.Buffer
	err := runClearDockerCacheAction(clearDockerCacheActionSpace, "unix:///tmp/x", filters.NewArgs(), &buf)
	require.NoError(t, err)
	assert.True(t, fake.usageCalled)
	assert.Contains(t, buf.String(), "TYPE")
}

// stubDockerClient swaps newDockerSystemClient for one returning the given fake.
// The returned func restores the original.
func stubDockerClient(t *testing.T, fake dockerSystemClient) func() {
	t.Helper()
	orig := newDockerSystemClient
	newDockerSystemClient = func(string) (dockerSystemClient, error) { return fake, nil }
	return func() { newDockerSystemClient = orig }
}
