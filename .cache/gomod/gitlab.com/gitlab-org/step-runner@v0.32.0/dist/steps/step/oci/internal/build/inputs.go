package build

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"
)

func ParseImageRef(image string) (name.Reference, error) {
	image = strings.TrimSpace(image)

	if image == "" {
		return nil, errors.New("required")
	}

	imageRef, err := name.ParseReference(image)
	if err != nil {
		return nil, err
	}

	if imageRef.Context().RegistryStr() == name.DefaultRegistry && !strings.Contains(image, name.DefaultRegistry) {
		return nil, fmt.Errorf("must contain a registry and a repository: %s", image)
	}

	if imageRef.Identifier() == name.DefaultTag && !strings.HasSuffix(image, name.DefaultTag) {
		return nil, fmt.Errorf("must contain a tag: %s", image)
	}

	if !oci.IsSemver(imageRef.Identifier()) {
		return nil, fmt.Errorf("must contain a valid semantic version: %s", imageRef.Identifier())
	}

	return imageRef, nil
}

func ParsePlatforms(platformsJSON, workDir string) (Artifacts, error) {
	var parsed map[string]struct {
		OSVersion  string            `json:"os.version"`
		OSFeatures []string          `json:"os.features"`
		Variant    string            `json:"variant"`
		Features   []string          `json:"features"`
		Files      map[string]string `json:"files"`
	}

	if err := unmarshal(platformsJSON, &parsed); err != nil {
		return nil, err
	}

	if len(parsed) == 0 {
		return nil, errors.New("must have at least one platform")
	}

	allArtifacts := NewArtifacts()

	for _, platformName := range slices.Sorted(maps.Keys(parsed)) {
		nameParts := strings.Split(platformName, "/")

		if len(nameParts) != 2 {
			return nil, fmt.Errorf("invalid platform os/arch: %s", platformName)
		}

		platform := &v1.Platform{
			OS:           strings.TrimSpace(nameParts[0]),
			Architecture: strings.TrimSpace(nameParts[1]),
			OSVersion:    strings.TrimSpace(parsed[platformName].OSVersion),
			OSFeatures:   trimSpaceInStrings(parsed[platformName].OSFeatures),
			Variant:      strings.TrimSpace(parsed[platformName].Variant),
			Features:     trimSpaceInStrings(parsed[platformName].Features),
		}

		if len(allArtifacts.ForPlatform(platform)) > 0 {
			return nil, fmt.Errorf(`platform "%s/%s" defined more than once`, platform.OS, platform.Architecture)
		}

		artifacts, err := buildArtifacts(platform, workDir, parsed[platformName].Files)
		if err != nil {
			return nil, fmt.Errorf(": %w", err)
		}

		allArtifacts = allArtifacts.Add(artifacts)
	}

	return allArtifacts, nil
}

func ParseCommon(filesJSON, workDir string) (Artifacts, error) {
	var parsed struct {
		Files map[string]string `json:"files"`
	}

	if err := unmarshal(filesJSON, &parsed); err != nil {
		return nil, err
	}

	return buildArtifacts(PlatformGeneric, workDir, parsed.Files)
}

func unmarshal(jsonInput string, into any) error {
	decoder := json.NewDecoder(strings.NewReader(jsonInput))
	decoder.DisallowUnknownFields()

	err := decoder.Decode(into)

	if errors.Is(err, io.ErrUnexpectedEOF) {
		return errors.New("unexpected end of JSON input")
	}

	return err
}

func buildArtifacts(platform *v1.Platform, workDir string, srcDst map[string]string) (Artifacts, error) {
	artifacts := make([]*Artifact, 0, len(srcDst))

	for _, srcPath := range slices.Sorted(maps.Keys(srcDst)) {
		src := strings.TrimSpace(srcPath)
		dst := strings.TrimSpace(srcDst[srcPath])

		if src == "" {
			return nil, fmt.Errorf("empty source path: %q: %q", srcPath, srcDst[srcPath])
		}

		if dst == "" {
			return nil, fmt.Errorf("empty destination path: %q: %q", srcPath, srcDst[srcPath])
		}

		src = filepath.Join(workDir, src)
		artifacts = append(artifacts, NewArtifact(platform, src, dst))
	}

	return NewArtifacts(artifacts...), nil
}

func trimSpaceInStrings(values []string) []string {
	trimmed := make([]string, 0, len(values))

	for _, value := range values {
		trimmed = append(trimmed, strings.TrimSpace(value))
	}

	return trimmed
}
