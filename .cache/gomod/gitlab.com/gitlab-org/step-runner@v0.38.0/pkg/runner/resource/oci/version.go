package oci

import (
	"fmt"
	"regexp"
	"strconv"
)

var fullSemverRe = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)(?:-([A-Za-z0-9-]*))?$`)

var partialVersionRe = regexp.MustCompile(`^(\d+)(?:\.(\d+)(?:\.(\d+)(?:-([A-Za-z0-9-]*))?)?)?$`)

func ParseSemanticVersion(version string) (*Version, error) {
	parts := fullSemverRe.FindStringSubmatch(version)

	if len(parts) < 4 {
		return nil, fmt.Errorf("parse version %s: does not conform to semver major.minor.patch", version)
	}

	major, err := strconv.ParseUint(parts[1], 10, 0)
	if err != nil {
		return nil, fmt.Errorf("parse version %s: does not conform to semver major.minor.patch", version)
	}

	minor, err := strconv.ParseUint(parts[2], 10, 0)
	if err != nil {
		return nil, fmt.Errorf("parse version %s: does not conform to semver major.minor.patch", version)
	}

	patch, err := strconv.ParseUint(parts[3], 10, 0)
	if err != nil {
		return nil, fmt.Errorf("parse version %s: does not conform to semver major.minor.patch", version)
	}

	release := parts[4]

	return NewVersion(major, minor, patch, release), nil
}

func IsSemver(version string) bool { return fullSemverRe.MatchString(version) }

// Parse a version that is not necessarily a valid semver.
func ParsePartialVersion(version string) []string {
	return partialVersionRe.FindStringSubmatch(version)
}

func IsPartialVersion(version string) bool { return partialVersionRe.MatchString(version) }

type Versions []*Version

type Version struct {
	major   uint64
	minor   uint64
	patch   uint64
	release string
}

func NewVersion(major, minor, patch uint64, release string) *Version {
	return &Version{
		major:   major,
		minor:   minor,
		patch:   patch,
		release: release,
	}
}

func (v *Version) IsReleaseCandidate() bool {
	return v.release != ""
}

func (v *Version) TagsToUpdate(existing Versions) []string {
	newTags := []string{fmt.Sprintf("%d.%d.%d", v.major, v.minor, v.patch)}

	if v.isMostRecentPatchForMajorMinor(existing) {
		newTags = append(newTags, fmt.Sprintf("%d.%d", v.major, v.minor))

		if v.isMostRecentMinorForMajor(existing) {
			newTags = append(newTags, fmt.Sprintf("%d", v.major))

			if v.isMostRecentMajor(existing) {
				newTags = append(newTags, "latest")
			}
		}
	}

	return newTags
}

func (v *Version) isMostRecentPatchForMajorMinor(existing Versions) bool {
	for _, e := range existing {
		if e.IsReleaseCandidate() {
			continue
		}

		if e.major != v.major || e.minor != v.minor {
			continue
		}

		if e.patch > v.patch {
			return false
		}
	}

	return true
}

func (v *Version) isMostRecentMinorForMajor(existing Versions) bool {
	for _, e := range existing {
		if e.IsReleaseCandidate() {
			continue
		}

		if e.major != v.major {
			continue
		}

		if e.minor > v.minor {
			return false
		}
	}

	return true
}

func (v *Version) isMostRecentMajor(existing []*Version) bool {
	for _, e := range existing {
		if e.IsReleaseCandidate() {
			continue
		}

		if e.major > v.major {
			return false
		}
	}

	return true
}

func (v *Version) String() string {
	if v.release != "" {
		return fmt.Sprintf("%d.%d.%d-%s", v.major, v.minor, v.patch, v.release)
	}
	return fmt.Sprintf("%d.%d.%d", v.major, v.minor, v.patch)
}

// Satisfies tests whether the Version satisfies a partial version. The Version satisfies a partial version when every
// version part in the partial version is equal to the same version part in the Version, including release. This
// handles the case where a partial image version 1.2.3 is requested, but the annotated Version in the pulled image is
// e.g 4.5.6. This condition is undefined so we should fail. partialVersion must be a partial version, not e.g. "latest"
// or a digest.
func (v *Version) Satisfies(partialVersion string) bool {
	if !IsPartialVersion(partialVersion) {
		return false
	}

	if IsSemver(partialVersion) {
		return partialVersion == v.String()
	}

	// partialVersion must be a subset of annotated
	if len(v.String()) < len(partialVersion) {
		return false
	}

	// the subsets must be equal
	if partialVersion != v.String()[:len(partialVersion)] {
		return false
	}

	// if the partialVersion version has a release, it must match the annotated version's release.
	rParts := ParsePartialVersion(partialVersion)
	return rParts[4] == "" || rParts[4] == v.release
}
