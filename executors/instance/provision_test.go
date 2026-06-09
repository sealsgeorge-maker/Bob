//go:build !integration && !windows

// Provisioning targets Linux instances and these manager-side tests assume a
// unix host (same-arch streaming of os.Executable, unix cache paths), so they
// are not built on Windows.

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

	cached        bool  // cache check reports the binary is already present
	cacheCheckErr error // cache check (`test -x`) Run fails with this error
	uploadErr     error // upload Run fails with this error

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
		if p.cacheCheckErr != nil {
			return p.cacheCheckErr
		}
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

func TestProvisionRunnerBinary_crossArchUbiFipsFallback(t *testing.T) {
	// FIPS managers ship only the ubi-fips prebuilt tarball; provisioning must
	// find it when no alpine tarball is present.
	dir := t.TempDir()
	withPrebuiltSearchPaths(t, dir)

	helperBytes := []byte("fips helper binary")
	writePrebuiltTarball(t, filepath.Join(dir, "prebuilt-ubi-fips-s390x.tar.xz"),
		helperBinaryPathInImage, int64(len(helperBytes)), helperBytes)

	script := &provisionScript{unameOS: "Linux", unameArch: "s390x", home: "/home/runner"}
	e := newProvisionExecutor(t, script)

	_, err := e.provisionRunnerBinary(t.Context())
	require.NoError(t, err)
	assert.Equal(t, helperBytes, script.uploaded.Bytes())
}

func TestProvisionRunnerBinary_unparseableUname(t *testing.T) {
	script := &provisionScript{unameOS: "", unameArch: "", home: "/home/runner"}
	e := newProvisionExecutor(t, script)

	_, err := e.provisionRunnerBinary(t.Context())
	require.Error(t, err)
	assert.ErrorContains(t, err, "could not determine the instance OS/arch")
}

func TestProvisionRunnerBinary_cacheCheckContextCancelledFailsFast(t *testing.T) {
	// A cache-check failure that coincides with a cancelled parent context must
	// fail fast rather than attempting a doomed upload.
	script := &provisionScript{
		unameOS:       hostUnameOS(),
		unameArch:     hostUnameArch(),
		home:          "/home/runner",
		cacheCheckErr: context.Canceled,
	}
	e := newProvisionExecutor(t, script)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := e.provisionRunnerBinary(ctx)
	require.Error(t, err)
	assert.ErrorIs(t, err, context.Canceled)
	assert.False(t, script.ran("mktemp"), "must not attempt upload after a cancelled cache check")
}

func TestCopyHelperBinaryFromTarball_rejectsBadSize(t *testing.T) {
	build := func(declared int64, body []byte) *bytes.Buffer {
		var buf bytes.Buffer
		xzw, err := xz.NewWriter(&buf)
		require.NoError(t, err)
		tw := tar.NewWriter(xzw)
		require.NoError(t, tw.WriteHeader(&tar.Header{
			Name: helperBinaryPathInImage, Mode: 0o755, Size: declared, Typeflag: tar.TypeReg,
		}))
		_, err = tw.Write(body)
		require.NoError(t, err)
		require.NoError(t, tw.Close())
		require.NoError(t, xzw.Close())
		return &buf
	}

	t.Run("zero size", func(t *testing.T) {
		err := copyHelperBinaryFromTarball(build(0, nil), io.Discard)
		require.Error(t, err)
		assert.ErrorContains(t, err, "unexpected size")
	})

	t.Run("oversize", func(t *testing.T) {
		restore := maxHelperBinarySize
		maxHelperBinarySize = 4
		defer func() { maxHelperBinarySize = restore }()

		err := copyHelperBinaryFromTarball(build(16, []byte("0123456789abcdef")), io.Discard)
		require.Error(t, err)
		assert.ErrorContains(t, err, "unexpected size")
	})

	t.Run("missing entry", func(t *testing.T) {
		var buf bytes.Buffer
		xzw, err := xz.NewWriter(&buf)
		require.NoError(t, err)
		tw := tar.NewWriter(xzw)
		require.NoError(t, tw.WriteHeader(&tar.Header{Name: "./other", Mode: 0o644, Size: 1, Typeflag: tar.TypeReg}))
		_, _ = tw.Write([]byte("x"))
		require.NoError(t, tw.Close())
		require.NoError(t, xzw.Close())

		err = copyHelperBinaryFromTarball(&buf, io.Discard)
		require.Error(t, err)
		assert.ErrorContains(t, err, "not found in prebuilt helper image")
	})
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

// newProvisioningConnectExecutor builds an executor with provisioning ENABLED
// (Runner is nil, so provisionEnabled defaults to true) and a runner command.
func newProvisioningConnectExecutor(client executors.Client) *executor {
	e := &executor{client: client}
	e.ExecutorOptions.Shell = common.ShellScriptInfo{Shell: "bash", RunnerCommand: "gitlab-runner"}
	e.Build = &common.Build{Job: spec.Job{ID: 1}}
	e.BuildLogger = buildlogger.New(nil, logrus.WithFields(logrus.Fields{}), buildlogger.Options{})
	return e
}

func TestConnect_provisioningEnabledThreadsPathIntoServe(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	client := executors.NewMockClient(t)
	var serveCommand string
	client.EXPECT().Run(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, opts executors.RunOptions) error {
			// Order matters: the serve command also contains "mktemp" (for its
			// socket dir), so match the more specific commands first.
			switch {
			case strings.Contains(opts.Command, "steps serve"):
				serveCommand = opts.Command
				fmt.Fprint(opts.Stdout, "step-runner is listening on socket /tmp/x/step-runner.sock\n")
				<-ctx.Done()
				return ctx.Err()
			case strings.Contains(opts.Command, "--version"):
				fmt.Fprint(opts.Stdout, versionOutput(common.AppVersion.Version))
				return nil
			case strings.Contains(opts.Command, "uname"):
				fmt.Fprintf(opts.Stdout, "%s\n%s\n\n/home/runner\n", hostUnameOS(), hostUnameArch())
				return nil
			case strings.Contains(opts.Command, "test -x"):
				return nil // not cached
			case strings.Contains(opts.Command, "mkdir -p"):
				_, _ = io.Copy(io.Discard, opts.Stdin) // drain the streamed binary
				return nil
			default:
				return fmt.Errorf("unexpected command: %s", opts.Command)
			}
		},
	)

	dial, err := newProvisioningConnectExecutor(client).Connect(ctx)
	require.NoError(t, err)
	require.NotNil(t, dial)

	// The provisioned, version-stamped cache path - not the bare runner command -
	// must be what serve (and later proxy) runs.
	want := fmt.Sprintf("/home/runner/.cache/gitlab-runner/gitlab-runner-%s-%s-%s",
		common.AppVersion.Version, runtime.GOOS, runtime.GOARCH)
	assert.Contains(t, serveCommand, shellQuote(want))
	assert.NotContains(t, serveCommand, "'gitlab-runner' steps serve", "serve must use the provisioned path, not the PATH binary")
}

func TestConnect_provisioningFailureAbortsConnect(t *testing.T) {
	client := executors.NewMockClient(t)
	// The platform probe (first Run) fails; Connect must surface it and never
	// reach serve.
	client.EXPECT().Run(mock.Anything, mock.Anything).
		Return(fmt.Errorf("ssh: connection refused")).Once()

	dial, err := newProvisioningConnectExecutor(client).Connect(t.Context())
	require.Error(t, err)
	assert.Nil(t, dial)
	assert.ErrorContains(t, err, "provision_runner_binary = false")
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
	// A trailing slash on XDG_CACHE_HOME/HOME must not produce a double slash.
	assert.Equal(t, "/x/gitlab-runner", provisionCacheDir("/x/", ""))
	assert.Equal(t, "/home/r/.cache/gitlab-runner", provisionCacheDir("", "/home/r/"))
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
	writePrebuiltTarball(t, filepath.Join(dir, fmt.Sprintf("prebuilt-alpine-%s.tar.xz", arch)), entryName, int64(len(helper)), helper)
}

// writePrebuiltTarball writes an xz-compressed rootfs tarball at path containing
// a decoy entry followed by entryName with the declared header size and body.
// declaredSize lets tests assert the size guard by lying about the entry size.
func writePrebuiltTarball(t *testing.T, path, entryName string, declaredSize int64, body []byte) {
	t.Helper()
	f, err := os.Create(path)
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
		Name: entryName, Mode: 0o755, Size: declaredSize, Typeflag: tar.TypeReg,
	}))
	_, err = tw.Write(body)
	require.NoError(t, err)

	require.NoError(t, tw.Close())
	require.NoError(t, xzw.Close())
}
