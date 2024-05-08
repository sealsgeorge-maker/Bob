package docker

import (
	"errors"
	"fmt"
	"strings"

	"github.com/magefile/mage/sh"
	"gopkg.in/yaml.v2"
)

type ManifestToolContext struct {
	platforms []string
	template  string
	target    string
}

func ManifestTool() ManifestToolContext {
	return ManifestToolContext{}
}

func (mt ManifestToolContext) Platforms(platforms []string) ManifestToolContext {
	mt.platforms = platforms
	return mt
}

func (mt ManifestToolContext) Template(template string) ManifestToolContext {
	mt.template = template
	return mt
}

func (mt ManifestToolContext) Target(target string) ManifestToolContext {
	mt.target = target
	return mt
}

func (mt ManifestToolContext) Push() error {
	return sh.RunWithV(
		map[string]string{},
		"manifest-tool",
		"push",
		"from-args",
		"--platforms", strings.Join(mt.platforms, ", "),
		"--template", mt.template,
		"--target", mt.target,
	)
}

type PlatformSpec struct {
	Os           string
	Architecture string
	Variant      string `yaml:",omitempty"`
}

func (p PlatformSpec) String() string {
	if p.Variant != "" {
		return fmt.Sprintf("%s/%s/%s", p.Os, p.Architecture, p.Variant)
	} else {
		return fmt.Sprintf("%s/%s", p.Os, p.Architecture)
	}
}

type ManifestComponent struct {
	Image    string
	Platform PlatformSpec
}

type ManifestToolSpec struct {
	// TODO: Tags?
	Image     string
	Manifests []ManifestComponent
}

func (mts *ManifestToolSpec) Render() (string, error) {
	if mts.Image == "" {
		return "", errors.New("no image name provided for manifest list")
	}

	if len(mts.Manifests) == 0 {
		return "", errors.New("no component images provided for manifest list")
	}

	src, err := yaml.Marshal(mts)
	if err != nil {
		return "", err
	}

	return string(src), nil
}
