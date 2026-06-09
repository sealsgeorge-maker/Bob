//go:build !integration

package instance

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/ulikunitz/xz"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/buildlogger"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	"gitlab.com/gitlab-org/gitlab-runner/executors"
)

// provisionScript drives the mocked client.Run calls a provisioning flow makes:
// the platform probe (uname), the cache existence check (test -x), and the
// upload (mktemp/cat). It records the issued commands and captures the uploaded
// bytes for assertions.
type provisionScript struct {
	unameOS   string // raw `uname -s`
	unameArch string // raw `uname -m`
	xdg, home string // XDG_CACHE_HOME / HOME

	cached    bool  // cache check reports the binary is already present
	uploadErr error // upload Run fails with this error

	commands []string
	uploaded bytes.Buffer
}

func (p *provisionScript) run(_ context.Context, opts executors.RunOptions) error {
	p.commands = append(p.commands, opts.Command)
	switch {
	case strings.Contains(opts.Command, "uname"):
		fmt.Fprintf(opts.Stdout, "%s\n%s\n%s\n%s\n", p.unameOS, p.unameArch, p.xdg, p.home)
		return nil
	case strings.Contains(opts.Command, "test -x"):
		if p.cached {
			_, _ = io.WriteString(opts.Stdout, "provisioned\n")
		}
		return nil
	case strings.Contains(opts.Command, "mktemp"):
		if p.uploadErr != nil {
			return p.uploadErr
		}
		if opts.Stdin != nil {
			_, _ = io.Copy(&p.uploaded, opts.Stdin)
		}
		return nil
	default:
		return fmt.Errorf("unexpected command: %s", opts.Command)
	}
}

func (p *provisionScript) ran(substr string) bool {
	for _, c := range p.commands {
		if strings.Contains(c, substr) {
			return true
		}
	}
	return false
}

func newProvisionExecutor(t *testing.T, script *provisionScript) *executor {
	t.Helper()
	client := executors.NewMockClient(t)
	client.EXPECT().Run(mock.Anything, mock.Anything).RunAndReturn(script.run).Maybe()

	e := &executor{client: client}
	e.Build = &common.Build{Job: spec.Job{ID: 1}}
	e.BuildLogger = buildlogger.New(nil, logrus.WithFields(logrus.Fields{}), buildlogger.Options{})
	return e
}

// hostUnameOS / hostUnameArch return raw uname values that normalize back to the
// running host's GOOS/GOARCH, so a probe using them exercises the same-arch path.
func hostUnameOS() string {
	switch runtime.GOOS {
	case "linux":
		return "Linux"
	case "darwin":
		return "Darwin"
	default:
		return runtime.GOOS
	}
}

func hostUnameArch() string {
	switch runtime.GOARCH {
	case "amd64":
		return "x86_64"
	case "arm64":
		return "aarch64"
	default:
		return runtime.GOARCH
	}
}

func TestProvisionRunnerBinary_sameArchCachedSkipsUpload(t *testing.T) {
	script := &provisionScript{
		unameOS:   hostUnameOS(),
		unameArch: hostUnameArch(),
		home:      "/home/runner",
		cached:    true,
	}
	e := newProvisionExecutor(t, script)

	path, err := e.provisionRunnerBinary(t.Context())
	require.NoError(t, err)

	want := fmt.Sprintf("/home/runner/.cache/gitlab-runner/gitlab-runner-%s-%s-%s",
		common.AppVersion.Version, runtime.GOOS, runtime.GOARCH)
	assert.Equal(t, want, path)
	assert.False(t, script.ran("mktemp"), "a cached binary must not be re-uploaded")
}

func TestProvisionRunnerBinary_sameArchStreamsExecutable(t *testing.T) {
	script := &provisionScript{
		unameOS:   hostUnameOS(),
		unameArch: hostUnameArch(),
		home:      "/home/runner",
	}
	e := newProvisionExecutor(t, script)

	path, err := e.provisionRunnerBinary(t.Context())
	require.NoError(t, err)

	want := fmt.Sprintf("/home/runner/.cache/gitlab-runner/gitlab-runner-%s-%s-%s",
		common.AppVersion.Version, runtime.GOOS, runtime.GOARCH)
	assert.Equal(t, want, path)

	// The upload command installs atomically into the cache dir.
	require.True(t, script.ran("mktemp"), "missing binary must be uploaded")
	var uploadCmd string
	for _, c := range script.commands {
		if strings.Contains(c, "mktemp") {
			uploadCmd = c
		}
	}
	assert.Contains(t, uploadCmd, "mkdir -p '/home/runner/.cache/gitlab-runner'")
	assert.Contains(t, uploadCmd, "chmod 700 '/home/runner/.cache/gitlab-runner'", "cache dir must be owner-only")
	assert.Contains(t, uploadCmd, `chmod 0700 "$tmp"`, "binary must be owner-only")
	assert.Contains(t, uploadCmd, "mv -f")
	assert.Contains(t, uploadCmd, shellQuote(want))

	// The streamed bytes must be the manager's own binary (the test binary here).
	exe, err := os.Executable()
	require.NoError(t, err)
	wantBytes, err := os.ReadFile(exe)
	require.NoError(t, err)
	assert.Equal(t, wantBytes, script.uploaded.Bytes(), "uploaded bytes must match os.Executable()")
}

func TestProvisionRunnerBinary_xdgCacheHome(t *testing.T) {
	script := &provisionScript{
		unameOS:   hostUnameOS(),
		unameArch: hostUnameArch(),
		xdg:       "/var/cache",
		home:      "/home/runner",
		cached:    true,
	}
	e := newProvisionExecutor(t, script)

	path, err := e.provisionRunnerBinary(t.Context())
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(path, "/var/cache/gitlab-runner/"),
		"XDG_CACHE_HOME must take precedence over HOME, got %q", path)
}

func TestProvisionRunnerBinary_noHomeFallsBackToTmp(t *testing.T) {
	script := &provisionScript{
		unameOS:   hostUnameOS(),
		unameArch: hostUnameArch(),
		cached:    true,
	}
	e := newProvisionExecutor(t, script)

	path, err := e.provisionRunnerBinary(t.Context())
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(path, "/tmp/gitlab-runner-cache/"),
		"no XDG/HOME must fall back to /tmp, got %q", path)
}

func TestProvisionRunnerBinary_windowsUnsupported(t *testing.T) {
	script := &provisionScript{
		unameOS:   "CYGWIN_NT-10.0",
		unameArch: "x86_64",
		home:      "/home/runner",
	}
	e := newProvisionExecutor(t, script)

	_, err := e.provisionRunnerBinary(t.Context())
	require.Error(t, err)
	assert.ErrorContains(t, err, "not supported on windows")
}

func TestProvisionRunnerBinary_crossArchMissingPrebuilt(t *testing.T) {
	// s390x is cross-arch on every CI host; with no prebuilt tarball available
	// the error must guide the operator.
	script := &provisionScript{
		unameOS:   "Linux",
		unameArch: "s390x",
		home:      "/home/runner",
	}
	e := newProvisionExecutor(t, script)

	withPrebuiltSearchPaths(t, t.TempDir())

	_, err := e.provisionRunnerBinary(t.Context())
	require.Error(t, err)
	assert.ErrorContains(t, err, "gitlab-runner-helper-images")
	assert.ErrorContains(t, err, "provision_runner_binary = false")
	assert.ErrorContains(t, err, "s390x")
}

func TestProvisionRunnerBinary_crossArchExtractsFromTarball(t *testing.T) {
	dir := t.TempDir()
	withPrebuiltSearchPaths(t, dir)

	helperBytes := []byte("fake gitlab-runner-helper binary contents")
	writePrebuiltFixture(t, dir, "s390x", helperBytes)

	script := &provisionScript{
		unameOS:   "Linux",
		unameArch: "s390x",
		home:      "/home/runner",
	}
	e := newProvisionExecutor(t, script)

	path, err := e.provisionRunnerBinary(t.Context())
	require.NoError(t, err)

	want := fmt.Sprintf("/home/runner/.cache/gitlab-runner/gitlab-runner-%s-linux-s390x", common.AppVersion.Version)
	assert.Equal(t, want, path)
	assert.Equal(t, helperBytes, script.uploaded.Bytes(),
		"uploaded bytes must be the gitlab-runner-helper extracted from the tarball")
}

func TestProvisionRunnerBinary_crossArchDotSlashEntry(t *testing.T) {
	// Real `docker export` tarballs prefix entries with "./"; the extraction
	// must match the helper binary regardless of that prefix.
	dir := t.TempDir()
	withPrebuiltSearchPaths(t, dir)

	helperBytes := []byte("fake helper from a docker-export tarball")
	writePrebuiltFixtureEntry(t, dir, "s390x", "./"+helperBinaryPathInImage, helperBytes)

	script := &provisionScript{unameOS: "Linux", unameArch: "s390x", home: "/home/runner"}
	e := newProvisionExecutor(t, script)

	_, err := e.provisionRunnerBinary(t.Context())
	require.NoError(t, err)
	assert.Equal(t, helperBytes, script.uploaded.Bytes())
}

func TestProvisionRunnerBinary_crossArchExtractionCachedOncePerArch(t *testing.T) {
	dir := t.TempDir()
	withPrebuiltSearchPaths(t, dir)
	writePrebuiltFixture(t, dir, "s390x", []byte("helper bytes"))

	provision := func() string {
		script := &provisionScript{unameOS: "Linux", unameArch: "s390x", home: "/home/runner"}
		e := newProvisionExecutor(t, script)
		_, err := e.provisionRunnerBinary(t.Context())
		require.NoError(t, err)
		return script.uploaded.String()
	}

	first := provision()

	helperBinaryCacheMu.Lock()
	cachedPath, ok := helperBinaryCache["s390x"]
	helperBinaryCacheMu.Unlock()
	require.True(t, ok, "extracted helper must be cached per arch on the manager")

	// A second provision of the same arch must reuse the cached extraction (the
	// tarball is not re-decoded), so deleting the source tarball must not break it.
	require.NoError(t, os.Remove(filepath.Join(dir, "prebuilt-alpine-s390x.tar.xz")))
	second := provision()

	assert.Equal(t, first, second)
	assert.FileExists(t, cachedPath, "cached extraction should persist for reuse")
}

func TestProvisionRunnerBinary_probeFailure(t *testing.T) {
	client := executors.NewMockClient(t)
	client.EXPECT().Run(mock.Anything, mock.Anything).
		Return(fmt.Errorf("ssh: connection refused")).Once()

	e := &executor{client: client}
	e.Build = &common.Build{Job: spec.Job{ID: 1}}
	e.BuildLogger = buildlogger.New(nil, logrus.WithFields(logrus.Fields{}), buildlogger.Options{})

	_, err := e.provisionRunnerBinary(t.Context())
	require.Error(t, err)
	assert.ErrorContains(t, err, "provision_runner_binary = false")
}

func TestProvisionRunnerBinary_uploadFailureSurfacesStderr(t *testing.T) {
	script := &provisionScript{
		unameOS:   hostUnameOS(),
		unameArch: hostUnameArch(),
		home:      "/home/runner",
		uploadErr: fmt.Errorf("exit status 1"),
	}
	e := newProvisionExecutor(t, script)

	_, err := e.provisionRunnerBinary(t.Context())
	require.Error(t, err)
	assert.ErrorContains(t, err, "streaming the gitlab-runner binary")
}

func TestProvisionEnabled(t *testing.T) {
	enabled := func(runner *common.RunnerConfig) bool {
		e := &executor{}
		e.Build = &common.Build{Runner: runner}
		return e.provisionEnabled()
	}
	ptr := func(b bool) *bool { return &b }

	assert.True(t, enabled(nil), "nil runner defaults to enabled")
	assert.True(t, enabled(&common.RunnerConfig{}), "no instance config defaults to enabled")
	assert.True(t, enabled(&common.RunnerConfig{
		RunnerSettings: common.RunnerSettings{Instance: &common.InstanceConfig{}},
	}), "nil toggle defaults to enabled")
	assert.True(t, enabled(&common.RunnerConfig{
		RunnerSettings: common.RunnerSettings{Instance: &common.InstanceConfig{ProvisionRunnerBinary: ptr(true)}},
	}))
	assert.False(t, enabled(&common.RunnerConfig{
		RunnerSettings: common.RunnerSettings{Instance: &common.InstanceConfig{ProvisionRunnerBinary: ptr(false)}},
	}), "explicit false opts out")
}

func TestNormalizeOS(t *testing.T) {
	for in, want := range map[string]string{
		"Linux":          "linux",
		"linux":          "linux",
		"Darwin":         "darwin",
		"CYGWIN_NT-10.0": "windows",
		"MINGW64_NT":     "windows",
		"MSYS_NT":        "windows",
		"FreeBSD":        "freebsd",
	} {
		assert.Equalf(t, want, normalizeOS(in), "normalizeOS(%q)", in)
	}
}

func TestNormalizeArch(t *testing.T) {
	for in, want := range map[string]string{
		"x86_64":      "amd64",
		"amd64":       "amd64",
		"aarch64":     "arm64",
		"arm64":       "arm64",
		"armv7l":      "arm",
		"i686":        "386",
		"s390x":       "s390x",
		"ppc64le":     "ppc64le",
		"riscv64":     "riscv64",
		"loongarch64": "loong64",
	} {
		assert.Equalf(t, want, normalizeArch(in), "normalizeArch(%q)", in)
	}
}

func TestHelperImageArch(t *testing.T) {
	assert.Equal(t, "x86_64", helperImageArch("amd64"))
	assert.Equal(t, "arm64", helperImageArch("arm64"))
	assert.Equal(t, "s390x", helperImageArch("s390x"))
}

func TestProvisionCacheDir(t *testing.T) {
	assert.Equal(t, "/x/gitlab-runner", provisionCacheDir("/x", "/home/r"))
	assert.Equal(t, "/home/r/.cache/gitlab-runner", provisionCacheDir("", "/home/r"))
	assert.Equal(t, "/tmp/gitlab-runner-cache", provisionCacheDir("", ""))
}

// withPrebuiltSearchPaths overrides the prebuilt search paths for the test and
// restores them afterwards. It also clears the manager-side helper-binary cache
// so cross-arch tests do not see each other's extracted binaries.
func withPrebuiltSearchPaths(t *testing.T, dirs ...string) {
	t.Helper()

	orig := prebuiltSearchPaths
	prebuiltSearchPaths = dirs

	helperBinaryCacheMu.Lock()
	origCache := helperBinaryCache
	helperBinaryCache = map[string]string{}
	helperBinaryCacheMu.Unlock()

	t.Cleanup(func() {
		prebuiltSearchPaths = orig
		helperBinaryCacheMu.Lock()
		helperBinaryCache = origCache
		helperBinaryCacheMu.Unlock()
	})
}

// writePrebuiltFixture writes a prebuilt-alpine-<arch>.tar.xz containing the
// gitlab-runner-helper binary (at helperBinaryPathInImage) with the given
// contents, plus a decoy file, into dir.
func writePrebuiltFixture(t *testing.T, dir, arch string, helper []byte) {
	t.Helper()
	writePrebuiltFixtureEntry(t, dir, arch, helperBinaryPathInImage, helper)
}

// writePrebuiltFixtureEntry is like writePrebuiltFixture but lets the test
// control the helper entry's tar name (e.g. a "./" prefix, as real
// `docker export` tarballs use).
func writePrebuiltFixtureEntry(t *testing.T, dir, arch, entryName string, helper []byte) {
	t.Helper()
	f, err := os.Create(filepath.Join(dir, fmt.Sprintf("prebuilt-alpine-%s.tar.xz", arch)))
	require.NoError(t, err)
	defer f.Close()

	xzw, err := xz.NewWriter(f)
	require.NoError(t, err)
	tw := tar.NewWriter(xzw)

	// A decoy entry preceding the helper ensures the scan walks past unrelated
	// files.
	require.NoError(t, tw.WriteHeader(&tar.Header{Name: "./entrypoint", Mode: 0o755, Size: 3, Typeflag: tar.TypeReg}))
	_, err = tw.Write([]byte("foo"))
	require.NoError(t, err)

	require.NoError(t, tw.WriteHeader(&tar.Header{
		Name: entryName, Mode: 0o755, Size: int64(len(helper)), Typeflag: tar.TypeReg,
	}))
	_, err = tw.Write(helper)
	require.NoError(t, err)

	require.NoError(t, tw.Close())
	require.NoError(t, xzw.Close())
}
