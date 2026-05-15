//go:build integration

// Behavioural tests for the `gitlab-runner clear-docker-cache` subcommand
// proposed in https://gitlab.com/gitlab-org/gitlab-runner/-/issues/36934.
//
// These tests intentionally do not import any internal symbols from the
// commands package: they build the gitlab-runner binary and probe its
// user-visible CLI surface. That way they:
//   - compile on a clean main where the subcommand does not exist;
//   - fail at runtime because the binary reports "Command not found";
//   - start passing only once the subcommand has been wired in.
//
// Run with: go test -tags integration ./commands/ -run TestClearDockerCache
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

// gitlabRunnerBinary builds gitlab-runner once per test binary run and
// returns the path to it. The build happens here (rather than in
// TestMain) so the cost is paid only when at least one of these tests
// actually runs.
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

// runClearCache runs `gitlab-runner clear-docker-cache <args>` and
// returns combined stdout+stderr plus the exit error.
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

// TestClearDockerCache_SubcommandIsRegistered asserts the subcommand is
// part of the gitlab-runner binary. On a baseline install where only
// the bash script ships, this fails with "Command not found".
func TestClearDockerCache_SubcommandIsRegistered(t *testing.T) {
	out, err := runClearCache(t, "--help")
	require.NoError(t, err, "subcommand should exist and return help cleanly\noutput:\n%s", out)
	assert.Contains(t, strings.ToLower(out), "clear-docker-cache",
		"help text should mention the subcommand name")
}

// TestClearDockerCache_DocumentsPodmanSupport asserts the user-visible
// contract for issue #36934: the help text must surface Podman so
// users discovering the command know it works for them.
func TestClearDockerCache_DocumentsPodmanSupport(t *testing.T) {
	out, err := runClearCache(t, "--help")
	require.NoError(t, err, "help should succeed\noutput:\n%s", out)
	assert.Contains(t, strings.ToLower(out), "podman",
		"help text should mention Podman so users discover the support")
}

// TestClearDockerCache_UsesPodmanHostFromConfig asserts that when a
// docker-family runner in config.toml points at a Podman socket, the
// command attempts to connect to *that* socket and not the default
// /var/run/docker.sock. We verify indirectly: on failure (the socket
// does not exist), the error must reference the path from config.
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

// TestClearDockerCache_HostFlagOverridesConfig asserts that an explicit
// --host bypasses config.toml entirely.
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

// TestClearDockerCache_BashShimForwardsToSubcommand asserts the legacy
// /usr/share/gitlab-runner/clear-docker-cache script forwards to the new
// subcommand so cron entries pointing at the old path keep working.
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
