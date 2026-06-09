package instance

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/ulikunitz/xz"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/executors"
)

// helperBinaryPathInImage is the location of the gitlab-runner-helper binary
// inside a prebuilt helper image rootfs (the `.tar.xz` is a `docker export` of
// the helper container). The helper binary carries the same `steps` subcommands
// the docker executor relies on (see executors/docker/steps.go).
const helperBinaryPathInImage = "usr/bin/gitlab-runner-helper"

// maxHelperBinarySize caps the bytes extracted from a prebuilt tarball, guarding
// against a corrupt or malicious (decompression-bomb) image. gitlab-runner-helper
// is well under this. It is a var only so tests can lower it.
var maxHelperBinarySize int64 = 512 << 20 // 512 MiB

// probeTimeout bounds the small pre-flight Runs (platform probe, cache check) so
// a wedged session cannot hold the whole job. Matches verifyRunnerBinary.
const probeTimeout = 60 * time.Second

// uploadTimeout bounds streaming the binary to the instance. Generous, since a
// large binary over a slow connector can take a while, but finite so a stalled
// transfer surfaces well before the job timeout.
const uploadTimeout = 10 * time.Minute

// prebuiltSearchPaths lists the directories searched for prebuilt helper-image
// tarballs, mirroring executors/docker/internal/prebuilt (which is an internal
// package and not importable here).
var prebuiltSearchPaths = buildPrebuiltSearchPaths()

func buildPrebuiltSearchPaths() []string {
	runner, _ := os.Executable()
	runnerFolder := filepath.Dir(runner)

	paths := []string{
		// When gitlab-runner runs from the repository root.
		filepath.Join(runnerFolder, "out/helper-images"),
		// When gitlab-runner runs from out/binaries.
		filepath.Join(runnerFolder, "../helper-images"),
	}
	if wd, err := os.Getwd(); err == nil {
		// When running from a temp dir, e.g. `go run`.
		paths = append(paths, filepath.Join(wd, "out/helper-images"))
	}
	if runtime.GOOS == "linux" {
		// The Linux packaged-app scenario: binary in /usr/bin, helper images in
		// /usr/lib/gitlab-runner/helper-images (the gitlab-runner-helper-images
		// package).
		paths = append(paths, filepath.Join(runnerFolder, "../lib/gitlab-runner/helper-images"))
	}
	return paths
}

// instancePlatform describes the instance, as probed over the connector, for
// the purpose of binary provisioning.
type instancePlatform struct {
	os       string // GOOS-style: linux, darwin, ...
	arch     string // GOARCH-style: amd64, arm64, ...
	cacheDir string // absolute cache directory on the instance
}

// provisionRunnerBinary streams a gitlab-runner binary onto the instance and
// returns the path to run it from. It is version-stamped and existence-checked
// so reused instances (max_use_count > 1) and concurrent jobs on the same VM
// (capacity_per_instance > 1) skip re-uploading and install atomically.
//
// Same OS+arch as the manager streams the manager's own binary (os.Executable),
// which is offline and version-exact. Otherwise the matching-arch
// gitlab-runner-helper binary is extracted from a prebuilt helper-image tarball
// on the manager and streamed; egress, if any, stays on the manager.
func (e *executor) provisionRunnerBinary(ctx context.Context) (string, error) {
	plat, err := e.probeInstancePlatform(ctx)
	if err != nil {
		return "", err
	}
	if plat.os == "windows" {
		return "", fmt.Errorf("native steps are not supported on windows instances")
	}

	version := common.AppVersion.Version
	dest := fmt.Sprintf("%s/gitlab-runner-%s-%s-%s", plat.cacheDir, version, plat.os, plat.arch)

	cached, err := e.binaryAlreadyProvisioned(ctx, dest)
	if err != nil {
		return "", err
	}
	if cached {
		return dest, nil
	}

	src, closeSrc, err := e.runnerBinarySource(plat)
	if err != nil {
		return "", err
	}
	defer func() { _ = closeSrc() }()

	if err := e.uploadBinary(ctx, plat.cacheDir, dest, src); err != nil {
		return "", err
	}
	return dest, nil
}

// provisionEnabled reports whether the gitlab-runner binary should be
// provisioned onto the instance. It defaults to true; only an explicit
// `provision_runner_binary = false` on [runners.instance] opts out.
func (e *executor) provisionEnabled() bool {
	if e.Build == nil || e.Build.Runner == nil {
		return true
	}
	return e.Build.Runner.Instance.ProvisionRunnerBinaryEnabled()
}

// probeInstancePlatform runs a single command on the instance to discover its
// OS, architecture, and cache directory.
func (e *executor) probeInstancePlatform(ctx context.Context) (instancePlatform, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	// stdout and stderr must be distinct buffers: some connectors (e.g. SSH)
	// drain them in separate goroutines and bytes.Buffer is not concurrency-safe.
	var stdout, stderr bytes.Buffer
	err := e.client.Run(ctx, executors.RunOptions{
		Command: `uname -s; uname -m; printf '%s\n' "${XDG_CACHE_HOME:-}"; printf '%s\n' "${HOME:-}"`,
		Stdout:  &stdout,
		Stderr:  &stderr,
	})
	if err != nil {
		return instancePlatform{}, fmt.Errorf(
			"probing the instance platform to provision the gitlab-runner binary failed (%w); "+
				"set `provision_runner_binary = false` on [runners.instance] to use the binary on the instance image",
			err,
		)
	}

	lines := strings.Split(strings.ReplaceAll(stdout.String(), "\r\n", "\n"), "\n")
	line := func(i int) string {
		if i < len(lines) {
			return strings.TrimSpace(lines[i])
		}
		return ""
	}

	osName := normalizeOS(line(0))
	arch := normalizeArch(line(1))
	if osName == "" || arch == "" {
		return instancePlatform{}, fmt.Errorf(
			"could not determine the instance OS/arch to provision the gitlab-runner binary (uname output: %q)",
			stdout.String(),
		)
	}

	return instancePlatform{
		os:       osName,
		arch:     arch,
		cacheDir: provisionCacheDir(line(2), line(3)),
	}, nil
}

// binaryAlreadyProvisioned reports whether an executable already exists at dest
// on the instance, so a re-upload can be skipped. A missing file is not an
// error (the `|| true` keeps the command's exit status zero); a genuine
// connector failure surfaces from the subsequent upload.
func (e *executor) binaryAlreadyProvisioned(ctx context.Context, dest string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	var stdout, stderr bytes.Buffer
	err := e.client.Run(ctx, executors.RunOptions{
		Command: fmt.Sprintf("test -x %s && echo provisioned || true", shellQuote(dest)),
		Stdout:  &stdout,
		Stderr:  &stderr,
	})
	if err != nil {
		// A missing binary is not an error here (the `|| true` keeps the exit
		// status zero), so a non-nil err is a genuine connector problem. If it is
		// the parent context ending, fail fast rather than attempting a doomed
		// upload; otherwise treat it as "not cached" and let the upload surface
		// the real error.
		if ctxErr := ctx.Err(); ctxErr != nil {
			return false, ctxErr
		}
		return false, nil
	}
	return strings.Contains(stdout.String(), "provisioned"), nil
}

// uploadBinary streams src into a fresh temp file in cacheDir and atomically
// renames it to dest. mktemp + atomic rename make concurrent uploaders on a
// shared instance safe: each writes its own temp file and the rename is
// last-writer-wins with identical, version-stamped content. On Linux, renaming
// over a binary another job is currently executing is safe - the running
// process keeps the old inode.
//
// The cache directory and binary are restricted to the owner (chmod 700 / 0700)
// so that on a multi-user VM another OS user cannot pre-create a binary at this
// predictable, version-stamped path and have the manager trust and execute it.
func (e *executor) uploadBinary(ctx context.Context, cacheDir, dest string, src io.Reader) error {
	ctx, cancel := context.WithTimeout(ctx, uploadTimeout)
	defer cancel()

	command := fmt.Sprintf(
		`mkdir -p %s && chmod 700 %s && tmp=$(mktemp %s/.gitlab-runner.XXXXXXXX) && cat > "$tmp" && chmod 0700 "$tmp" && mv -f "$tmp" %s`,
		shellQuote(cacheDir), shellQuote(cacheDir), shellQuote(cacheDir), shellQuote(dest),
	)

	var stderr bytes.Buffer
	err := e.client.Run(ctx, executors.RunOptions{
		Command: command,
		Stdin:   src,
		Stderr:  &stderr,
	})
	if err != nil {
		return fmt.Errorf(
			"streaming the gitlab-runner binary onto the instance failed: %w%s",
			err, formatStderr(stderr.String()),
		)
	}
	return nil
}

// runnerBinarySource returns a reader for the binary to provision and a closer
// to release its backing resources. Same OS+arch streams the manager's own
// binary; otherwise it extracts the matching-arch gitlab-runner-helper from a
// prebuilt helper-image tarball.
func (e *executor) runnerBinarySource(plat instancePlatform) (io.Reader, func() error, error) {
	if plat.os == runtime.GOOS && plat.arch == runtime.GOARCH {
		exe, err := os.Executable()
		if err != nil {
			return nil, nil, fmt.Errorf("locating the manager gitlab-runner binary: %w", err)
		}
		f, err := os.Open(exe)
		if err != nil {
			return nil, nil, fmt.Errorf("opening the manager gitlab-runner binary %q: %w", exe, err)
		}
		return f, f.Close, nil
	}

	return openHelperBinaryFromPrebuilt(plat.arch)
}

// helperBinaryCache memoizes the gitlab-runner-helper binary extracted from a
// prebuilt tarball, keyed by GOARCH, as a path to a file on the manager. The
// manager version is fixed for the process lifetime, so the xz/tar decode (slow
// in pure Go) runs at most once per architecture no matter how many instances
// are provisioned, and concurrent extractions are serialized by the mutex.
var (
	helperBinaryCacheMu sync.Mutex
	helperBinaryCache   = map[string]string{}
)

// openHelperBinaryFromPrebuilt returns a reader over the gitlab-runner-helper
// binary for the given GOARCH and a closer for it. The helper binary is
// statically linked and identical across image flavors, so alpine is used as
// the universal source, with ubi-fips as a fallback for FIPS managers (which
// ship only that flavor). Extraction is cached per GOARCH on the manager.
func openHelperBinaryFromPrebuilt(goarch string) (io.Reader, func() error, error) {
	path, err := cachedHelperBinaryPath(goarch)
	if err != nil {
		return nil, nil, err
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, nil, fmt.Errorf("opening cached gitlab-runner-helper %q: %w", path, err)
	}
	return f, f.Close, nil
}

func cachedHelperBinaryPath(goarch string) (string, error) {
	helperBinaryCacheMu.Lock()
	defer helperBinaryCacheMu.Unlock()

	if path, ok := helperBinaryCache[goarch]; ok {
		if _, err := os.Stat(path); err == nil {
			return path, nil
		}
		// The cached file vanished (e.g. temp-dir cleanup); re-extract.
		delete(helperBinaryCache, goarch)
	}

	path, err := extractHelperBinaryToFile(goarch)
	if err != nil {
		return "", err
	}
	helperBinaryCache[goarch] = path
	return path, nil
}

// extractHelperBinaryToFile locates the prebuilt tarball for goarch, extracts
// gitlab-runner-helper from it into a temp file on the manager, and returns that
// path.
func extractHelperBinaryToFile(goarch string) (string, error) {
	src, srcPath, err := openPrebuiltTarball(goarch)
	if err != nil {
		return "", err
	}
	defer src.Close()

	out, err := os.CreateTemp("", fmt.Sprintf("gitlab-runner-helper-%s-*", goarch))
	if err != nil {
		return "", fmt.Errorf("creating temp file for gitlab-runner-helper: %w", err)
	}
	defer out.Close()

	if err := copyHelperBinaryFromTarball(src, out); err != nil {
		_ = os.Remove(out.Name())
		return "", fmt.Errorf("extracting gitlab-runner-helper from %q: %w", srcPath, err)
	}
	return out.Name(), nil
}

// openPrebuiltTarball finds and opens the prebuilt helper-image tarball for the
// given GOARCH, returning the open file and its path.
func openPrebuiltTarball(goarch string) (*os.File, string, error) {
	helperArch := helperImageArch(goarch)

	names := []string{
		fmt.Sprintf("prebuilt-alpine-%s.tar.xz", helperArch),
		// FIPS managers ship only the ubi-fips flavor.
		fmt.Sprintf("prebuilt-ubi-fips-%s.tar.xz", helperArch),
	}
	if helperArch == "x86_64" {
		// Future-proofing: the tarball may be named with amd64 over x86_64.
		names = append(names, "prebuilt-alpine-amd64.tar.xz", "prebuilt-ubi-fips-amd64.tar.xz")
	}

	var tried []string
	for _, dir := range prebuiltSearchPaths {
		for _, name := range names {
			path := filepath.Join(dir, name)
			tried = append(tried, path)
			if f, err := os.Open(path); err == nil {
				return f, path, nil
			}
		}
	}

	return nil, "", fmt.Errorf(
		"cannot provision the gitlab-runner binary for instance architecture %q: no prebuilt helper image found "+
			"(searched: %s); install the gitlab-runner-helper-images package on the manager, or set "+
			"`provision_runner_binary = false` on [runners.instance] and bake a %s gitlab-runner binary into the instance image",
		goarch, strings.Join(tried, ", "), goarch,
	)
}

// copyHelperBinaryFromTarball decompresses the xz rootfs tarball and copies the
// gitlab-runner-helper entry into out, bounded by maxHelperBinarySize to guard
// against a corrupt or malicious (decompression-bomb) image.
func copyHelperBinaryFromTarball(src io.Reader, out io.Writer) error {
	xzr, err := xz.NewReader(src)
	if err != nil {
		return fmt.Errorf("opening xz stream: %w", err)
	}

	tr := tar.NewReader(xzr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return fmt.Errorf("%q not found in prebuilt helper image", helperBinaryPathInImage)
		}
		if err != nil {
			return fmt.Errorf("reading tar stream: %w", err)
		}

		if isHelperBinaryEntry(hdr) {
			return copyTarEntry(out, tr, hdr)
		}
	}
}

// isHelperBinaryEntry reports whether hdr is the gitlab-runner-helper regular
// file (tolerating the "./" prefix real docker-export tarballs use).
func isHelperBinaryEntry(hdr *tar.Header) bool {
	return hdr.Typeflag == tar.TypeReg && strings.TrimPrefix(hdr.Name, "./") == helperBinaryPathInImage
}

// copyTarEntry copies the current tar entry into out, bounded by
// maxHelperBinarySize to guard against a corrupt or malicious (bomb) image.
func copyTarEntry(out io.Writer, tr io.Reader, hdr *tar.Header) error {
	if hdr.Size <= 0 || hdr.Size > maxHelperBinarySize {
		return fmt.Errorf("%q has an unexpected size of %d bytes", helperBinaryPathInImage, hdr.Size)
	}

	n, err := io.Copy(out, io.LimitReader(tr, maxHelperBinarySize))
	if err != nil {
		return fmt.Errorf("copying %q: %w", helperBinaryPathInImage, err)
	}
	if n != hdr.Size {
		return fmt.Errorf("%q is truncated: copied %d of %d bytes", helperBinaryPathInImage, n, hdr.Size)
	}
	return nil
}

// provisionCacheDir resolves the instance cache directory from the probed
// XDG_CACHE_HOME and HOME, falling back to /tmp when neither is set (e.g. a
// daemon user without a home), so provisioning still works.
//
// These are remote POSIX paths on the instance, so we use path.Join (always
// "/"-separated, regardless of the manager's OS) rather than filepath.Join; it
// also collapses a trailing slash on XDG_CACHE_HOME/HOME into a clean path.
func provisionCacheDir(xdgCacheHome, home string) string {
	switch {
	case xdgCacheHome != "":
		return path.Join(xdgCacheHome, "gitlab-runner")
	case home != "":
		return path.Join(home, ".cache", "gitlab-runner")
	default:
		return "/tmp/gitlab-runner-cache"
	}
}

// normalizeOS maps `uname -s` output to a GOOS-style token.
func normalizeOS(uname string) string {
	switch s := strings.ToLower(uname); s {
	case "linux":
		return "linux"
	case "darwin":
		return "darwin"
	default:
		// Windows has no uname; a CYGWIN/MINGW/MSYS prefix indicates a Windows
		// host running a POSIX shell.
		if strings.HasPrefix(s, "cygwin") || strings.HasPrefix(s, "mingw") || strings.HasPrefix(s, "msys") {
			return "windows"
		}
		return s
	}
}

// normalizeArch maps `uname -m` output to a GOARCH-style token.
func normalizeArch(uname string) string {
	switch strings.ToLower(uname) {
	case "x86_64", "amd64":
		return "amd64"
	case "aarch64", "arm64":
		return "arm64"
	case "armv6l", "armv7l", "armv8l", "arm":
		return "arm"
	case "i386", "i486", "i586", "i686":
		return "386"
	case "ppc64le":
		return "ppc64le"
	case "s390x":
		return "s390x"
	case "riscv64":
		return "riscv64"
	case "loongarch64", "loong64":
		return "loong64"
	default:
		return strings.ToLower(uname)
	}
}

// helperImageArch maps a GOARCH token to the architecture token used in
// prebuilt helper-image filenames (see helpers/container/helperimage).
func helperImageArch(goarch string) string {
	if goarch == "amd64" {
		return "x86_64"
	}
	return goarch
}

// formatStderr renders captured stderr for inclusion in an error message,
// returning an empty string when there is nothing to add.
func formatStderr(stderr string) string {
	if s := strings.TrimSpace(stderr); s != "" {
		return fmt.Sprintf(" (%s)", s)
	}
	return ""
}
