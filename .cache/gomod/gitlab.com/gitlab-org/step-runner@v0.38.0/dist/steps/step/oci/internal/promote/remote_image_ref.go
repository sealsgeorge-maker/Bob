package promote

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/go-containerregistry/pkg/name"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"

	"gitlab.com/gitlab-org/step-runner/dist/steps/step/oci/internal/build"
)

var semVerRe = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)(-.*)?$`)

type RemoteImageRef struct {
	ref     name.Reference
	version *oci.Version
}

func ParseRemoteImageRef(toImage, version string) (*RemoteImageRef, error) {
	toImage = strings.TrimSpace(toImage)
	version = strings.TrimSpace(version)

	if toImage == "" {
		return nil, errors.New("to image is required")
	}

	if version == "" {
		return nil, errors.New("version is required")
	}

	versionParts := semVerRe.FindStringSubmatch(version)

	if len(versionParts) != 5 {
		return nil, fmt.Errorf("version does not conform to semantic versioning major.minor.patch[-release]: %s", version)
	}

	major, err := strconv.ParseUint(versionParts[1], 10, 0)
	if err != nil {
		return nil, fmt.Errorf("major version %s: %w", versionParts[1], err)
	}

	minor, err := strconv.ParseUint(versionParts[2], 10, 0)
	if err != nil {
		return nil, fmt.Errorf("minor version: %s: %w", versionParts[2], err)
	}

	patch, err := strconv.ParseUint(versionParts[3], 10, 0)
	if err != nil {
		return nil, fmt.Errorf("patch version: %s: %w", versionParts[3], err)
	}

	release := versionParts[4]
	ref, err := build.ParseImageRef(fmt.Sprintf("%s:%d.%d.%d%s", toImage, major, minor, patch, release))
	if err != nil {
		return nil, fmt.Errorf("to image: %w", err)
	}

	return &RemoteImageRef{
		ref:     ref,
		version: oci.NewVersion(major, minor, patch, release),
	}, nil
}

func (ri *RemoteImageRef) MajorMinorPatch() name.Reference {
	return ri.ref
}

func (ri *RemoteImageRef) String() string {
	return ri.ref.String()
}

func (ri *RemoteImageRef) Repository() name.Repository {
	return ri.ref.Context()
}

// SemVerRefs determines which tags should be created for the published release.
// Releasing will update the appropriate major and major.minor tags.
// Releasing will update the latest tag if it is the latest version to be released.
// Releasing a release candidate (e.g. 1.4.5-rc1) does not update major/minor/patch tags.
func (ri *RemoteImageRef) SemVerRefs(ctx context.Context, existingTags []string) ([]name.Reference, error) {
	if ri.version.IsReleaseCandidate() {
		return []name.Reference{ri.ref}, nil
	}

	newTags := ri.version.TagsToUpdate(ri.parseSemanticVersions(ctx, existingTags))
	refs := make([]name.Reference, 0, len(newTags))

	for _, tag := range newTags {
		ref, err := ri.buildRefForTag(tag)
		if err != nil {
			return nil, fmt.Errorf("finding tags to publish: %w", err)
		}

		refs = append(refs, ref)
	}

	return refs, nil
}

func (ri *RemoteImageRef) buildRefForTag(tag string) (name.Reference, error) {
	ref, err := name.ParseReference(fmt.Sprintf("%s:%s", ri.ref.Context().Name(), tag))
	if err != nil {
		return nil, fmt.Errorf("creating ref for tag %s: %w", tag, err)
	}

	return ref, nil
}

func (ri *RemoteImageRef) parseSemanticVersions(ctx context.Context, tags []string) oci.Versions {
	versions := make([]*oci.Version, 0)

	for _, tag := range tags {
		version, err := oci.ParseSemanticVersion(tag)
		if err != nil {
			log.Debug(ctx, "ignoring published tag", "err", err.Error())
			continue
		}

		versions = append(versions, version)
	}

	return versions
}
