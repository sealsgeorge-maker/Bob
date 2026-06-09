package bldr

import (
	"testing"

	v1 "github.com/google/go-containerregistry/pkg/v1"

	ociBldr "gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"

	"gitlab.com/gitlab-org/step-runner/dist/steps/step/oci/internal/build"
)

type OCIArtifactBuilder struct {
	from     string
	to       string
	platform *v1.Platform
}

func OCIArtifact(t *testing.T) *OCIArtifactBuilder {
	return &OCIArtifactBuilder{
		from:     t.TempDir(),
		to:       "/my_step",
		platform: ociBldr.OCIPlatform.LinuxARM64,
	}
}

func (bldr *OCIArtifactBuilder) Generic() *OCIArtifactBuilder {
	return bldr.WithPlatform(ociBldr.OCIPlatform.Generic)
}

func (bldr *OCIArtifactBuilder) LinuxAMD64() *OCIArtifactBuilder {
	return bldr.WithPlatform(ociBldr.OCIPlatform.LinuxAMD64)
}

func (bldr *OCIArtifactBuilder) LinuxARM64() *OCIArtifactBuilder {
	return bldr.WithPlatform(ociBldr.OCIPlatform.LinuxARM64)
}

func (bldr *OCIArtifactBuilder) WithPlatform(platform *v1.Platform) *OCIArtifactBuilder {
	bldr.platform = platform
	return bldr
}

func (bldr *OCIArtifactBuilder) WithFrom(from string) *OCIArtifactBuilder {
	bldr.from = from
	return bldr
}

func (bldr *OCIArtifactBuilder) WithTo(to string) *OCIArtifactBuilder {
	bldr.to = to
	return bldr
}

func (bldr *OCIArtifactBuilder) Build() *build.Artifact {
	return build.NewArtifact(bldr.platform, bldr.from, bldr.to)
}

func (bldr *OCIArtifactBuilder) BuildArtifacts() build.Artifacts {
	return build.NewArtifacts(bldr.Build())
}
