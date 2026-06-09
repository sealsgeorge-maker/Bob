package bldr

import (
	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"
)

var Version = struct {
	OneZeroZero *oci.Version
	OneOneZero  *oci.Version
}{
	OneZeroZero: oci.NewVersion(1, 0, 0, ""),
	OneOneZero:  oci.NewVersion(1, 1, 0, ""),
}
