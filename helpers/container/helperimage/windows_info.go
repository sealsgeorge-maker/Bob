package helperimage

import (
	"fmt"

	"gitlab.com/gitlab-org/gitlab-runner/helpers/container/windows"
)

// ltsc maps a supported Windows version to its LTSC marketing year. This is the
// one fact that doesn't follow from the version string (e.g. 24H2 -> 2025); the
// image tag and prebuilt bundle names are then derived from it by pattern.
var ltsc = map[string]string{
	windows.V1809: "ltsc2019",
	windows.V21H2: "ltsc2022",
	windows.V24H2: "ltsc2025",
}

type windowsInfo struct{}

func (w *windowsInfo) Create(revision string, cfg Config) (Info, error) {
	version, err := windows.Version(cfg.KernelVersion)
	if err != nil {
		return Info{}, fmt.Errorf("detecting base image: %w", err)
	}

	ltscYear, ok := ltsc[version]
	if !ok {
		return Info{}, fmt.Errorf("detecting base image: %w: %v", windows.ErrUnsupportedWindowsVersion, version)
	}

	// Normalise the architecture reported by the Docker daemon (or config) to the
	// token used in helper image names, raising an error when architecture is
	// unrecognized.
	arch := cfg.Architecture
	switch arch {
	case platformAmd64, archX8664:
		arch = archX8664
	case platformAarch64, archArm64:
		arch = archArm64
	default:
		return Info{}, fmt.Errorf(
			"%w: Unrecognized %q architecture",
			windows.ErrUnsupportedWindowsArchitecture, arch)
	}

	// Microsoft only publishes non-x86_64 base images for Windows Server 2025
	// (24H2) and later; reject impossible host/version combinations instead of
	// silently serving an x86_64 image.
	if arch != archX8664 && (version == windows.V21H2 || version == windows.V1809) {
		return Info{}, fmt.Errorf(
			"%w: %q is not available on Windows version %s",
			windows.ErrUnsupportedWindowsArchitecture, arch, version)
	}

	cmd := getPowerShellCmd(cfg.Shell)
	if cfg.ProxyExec {
		cmd = append([]string{"gitlab-runner-helper", "proxy-exec", "--bootstrap"}, cmd...)
	}

	return Info{
		Architecture: arch,
		Name:         GitLabRegistryName,
		Tag:          fmt.Sprintf("%s-%s-servercore%s", arch, revision, version),
		Cmd:          cmd,
		Prebuilt:     fmt.Sprintf("prebuilt-windows-servercore-%s-%s", ltscYear, arch),
	}, nil
}
