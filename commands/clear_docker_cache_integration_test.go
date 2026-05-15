//go:build integration

package commands_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	clearCacheBinPath  string
	clearCacheBuildErr error
	clearCacheBuildOnce sync.Once
)

func gitlabRunnerBinary(t *testing.T) string {
	t.Helper()
	clearCacheBuildOnce.Do(func() {
		repoRootBytes, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
		if err != nil {
			clearCacheBuildErr = fmt.Errorf("locate repo root: %w", err)
			return
		}
		root := strings.TrimSpace(string(repoRootBytes))

		bin := filepath.Join(os.TempDir(), "gitlab-runner-clear-docker-cache-test")
		cmd := exec.Command("go", "build", "-o", bin, ".")
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			clearCacheBuildErr = fmt.Errorf("build gitlab-runner: %s: %w", out, err)
			return
		}
		clearCacheBinPath = bin
	})
	require.NoError(t, clearCacheBuildErr)
	return clearCacheBinPath
}

func runClearCache(t *testing.T, args ...string) (string, error) {
	t.Helper()
	bin := gitlabRunnerBinary(t)
	cmd := exec.Command(bin, append([]string{"clear-docker-cache"}, args...)...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
	return path
}

func TestClearDockerCache_SubcommandIsRegistered(t *testing.T) {
	out, err := runClearCache(t, "--help")
	require.NoError(t, err, "subcommand should exist and return help cleanly\noutput:\n%s", out)
	assert.Contains(t, strings.ToLower(out), "clear-docker-cache",
		"help text should mention the subcommand name")
}

func TestClearDockerCache_DocumentsPodmanSupport(t *testing.T) {
	out, err := runClearCache(t, "--help")
	require.NoError(t, err, "help should succeed\noutput:\n%s", out)
	assert.Contains(t, strings.ToLower(out), "podman",
		"help text should mention Podman so users discover the support")
}

func TestClearDockerCache_UsesPodmanHostFromConfig(t *testing.T) {
	podmanSock := "unix:///tmp/clear-docker-cache-test-podman-nonexistent.sock"
	configPath := writeConfig(t, fmt.Sprintf(`
[[runners]]
  name = "test"
  url = "https://example.com"
  token = "abc"
  executor = "docker"
  [runners.docker]
    host = %q
    image = "alpine:latest"
`, podmanSock))

	out, err := runClearCache(t, "--config", configPath, "prune")
	require.Error(t, err, "expected failure: the socket does not exist\noutput:\n%s", out)
	assert.Contains(t, out, podmanSock,
		"output should reference the Podman socket from config.toml, proving the command read it")
}

func TestClearDockerCache_HostFlagOverridesConfig(t *testing.T) {
	configSock := "unix:///tmp/clear-docker-cache-test-from-config.sock"
	overrideSock := "unix:///tmp/clear-docker-cache-test-override.sock"
	configPath := writeConfig(t, fmt.Sprintf(`
[[runners]]
  name = "test"
  url = "https://example.com"
  token = "abc"
  executor = "docker"
  [runners.docker]
    host = %q
    image = "alpine:latest"
`, configSock))

	out, _ := runClearCache(t, "--config", configPath, "--host", overrideSock, "prune")
	assert.Contains(t, out, overrideSock,
		"output should show the --host override is used\noutput:\n%s", out)
	assert.NotContains(t, out, configSock,
		"output must NOT reference the config host when --host is set\noutput:\n%s", out)
}

func TestClearDockerCache_BashShimForwardsToSubcommand(t *testing.T) {
	bin := gitlabRunnerBinary(t)

	repoRootBytes, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	require.NoError(t, err)
	shim := filepath.Join(strings.TrimSpace(string(repoRootBytes)),
		"packaging", "root", "usr", "share", "gitlab-runner", "clear-docker-cache")

	cmd := exec.Command("bash", shim, "--help")
	cmd.Env = append(os.Environ(), "GITLAB_RUNNER_BIN="+bin)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "shim should forward to the subcommand and succeed\noutput:\n%s", out)
	assert.Contains(t, strings.ToLower(string(out)), "podman",
		"shim should reach the new subcommand whose help mentions Podman")
}
