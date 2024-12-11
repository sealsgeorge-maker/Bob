package docker

import (
	"strings"

	"github.com/magefile/mage/sh"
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
