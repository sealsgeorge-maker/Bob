package images

import (
	"bytes"
	"fmt"
	"strings"
	"text/template"

	"github.com/samber/lo"
	"gitlab.com/gitlab-org/gitlab-runner/magefiles/build"
	"gitlab.com/gitlab-org/gitlab-runner/magefiles/ci"
	"gitlab.com/gitlab-org/gitlab-runner/magefiles/docker"
	"gitlab.com/gitlab-org/gitlab-runner/magefiles/env"
)

const helperImageOverrideEntrypoint = `["/usr/bin/dumb-init", "/entrypoint"]`

var helperImageName = env.NewDefault("HELPER_IMAGE_NAME", "gitlab-runner-helper")

var platformMap = map[string]string{
	"x86_64":  "linux/amd64",
	"arm":     "linux/arm/v7",
	"arm64":   "linux/arm64/v8",
	"s390x":   "linux/s390x",
	"ppc64le": "linux/ppc64le",
	"riscv64": "linux/riscv64",
}

var flavorsSupportingPWSH = []string{
	"alpine",
	"alpine3.16",
	"alpine3.17",
	"alpine3.18",
	"ubuntu",
}

type helperBuild struct {
	archive  string
	platform string
	tags     helperTagsList
}

type helperTagsList struct {
	suffix           string
	baseTemplate     string
	manifestTemplate string
	prefix           string
	arch             string
	imageName        string
	registryImage    string

	isLatest   bool
	isManifest bool
}

func newHelperTagsList(prefix, suffix, arch, imageName, registryImage string) helperTagsList {
	return helperTagsList{
		prefix:           prefix,
		suffix:           suffix,
		arch:             arch,
		imageName:        imageName,
		registryImage:    registryImage,
		baseTemplate:     "{{ .RegistryImage }}/{{ .ImageName }}:{{ .Prefix }}-{{ .Arch}}-",
		manifestTemplate: "{{ .RegistryImage }}/{{ .ImageName }}:{{ .Prefix }}-{{ .Revision }}", // TODO: handle ref tag as well
	}
}

func (l helperTagsList) asLatest(v bool) helperTagsList {
	l.isLatest = v
	return l
}

func (l helperTagsList) asManifest(v bool) helperTagsList {
	l.isManifest = v
	return l
}

func (l helperTagsList) render(raw string) string {
	context := struct {
		RegistryImage string
		ImageName     string
		Prefix        string
		Arch          string
		Revision      string
		RefTag        string
	}{
		RegistryImage: l.registryImage,
		ImageName:     l.imageName,
		Prefix:        l.prefix,
		Arch:          l.arch,
		Revision:      build.Revision(),
		RefTag:        build.RefTag(),
	}

	base := l.baseTemplate
	if l.isManifest {
		base = l.manifestTemplate
	}

	var out bytes.Buffer
	tmpl := lo.Must(template.New("tmpl").Parse(base + raw + l.suffix))

	lo.Must0(tmpl.Execute(&out, &context))

	return out.String()
}

func (l helperTagsList) revisionTag() string {
	return l.render("{{ .Revision }}")
}

func (l helperTagsList) versionTag() string {
	return l.render("{{ .RefTag }}")
}

func (l helperTagsList) latestTag() (string, bool) {
	return l.render("latest"), l.isLatest
}

func (l helperTagsList) manifestTag() string {
	return l.render("")
}

func (l helperTagsList) all() []string {
	if l.isManifest {
		return []string{
			l.manifestTag(),
		}
	}

	all := []string{
		l.revisionTag(),
		l.versionTag(),
	}
	if latest, isLatest := l.latestTag(); isLatest {
		all = append(all, latest)
	}

	return all
}

func (l helperTagsList) String() string {
	return strings.Join(l.all(), ", ")
}

type helperBlueprintImpl struct {
	build.BlueprintBase

	data blueprintData
}

type blueprintData struct {
	helperImages  []helperBuild
	manifestBuild helperBuild
	prefix        string
}

func (b helperBlueprintImpl) Dependencies() []build.Component {
	return lo.Map(b.Data().helperImages, func(item helperBuild, _ int) build.Component {
		return build.NewDockerImageArchive(item.archive)
	})
}

func (b helperBlueprintImpl) Artifacts() []build.Component {
	images := lo.Flatten(lo.Map(b.Data().helperImages, func(item helperBuild, _ int) []build.Component {
		return lo.Map(item.tags.all(), func(item string, _ int) build.Component {
			return build.NewDockerImage(item)
		})
	}))

	return append(images, build.NewDockerImageManifest(b.Data().manifestBuild.tags.manifestTag()))
}

func (b helperBlueprintImpl) Data() blueprintData {
	return b.data
}

func AssembleReleaseHelper(flavor, prefix string) build.TargetBlueprint[build.Component, build.Component, blueprintData] {
	var archs []string
	switch flavor {
	case "ubi-fips":
		archs = []string{"x86_64"}
	case "alpine-edge":
		archs = []string{"x86_64", "arm", "arm64", "s390x", "ppc64le", "riscv64"}
	default:
		archs = []string{"x86_64", "arm", "arm64", "s390x", "ppc64le"}
	}

	builds := helperBlueprintImpl{
		BlueprintBase: build.NewBlueprintBase(ci.RegistryImage, ci.RegistryAuthBundle, docker.BuilderEnvBundle, helperImageName),
		data: blueprintData{
			helperImages: []helperBuild{},
			prefix:       prefix,
		},
	}

	imageName := builds.Env().Value(helperImageName)
	registryImage := builds.Env().Value(ci.RegistryImage)

	builds.data.manifestBuild = helperBuild{
		tags: newHelperTagsList(prefix, "", "", imageName, registryImage).asManifest(true), // TODO: latest?
	}

	for _, arch := range archs {
		builds.data.helperImages = append(builds.data.helperImages, helperBuild{
			archive:  fmt.Sprintf("out/helper-images/prebuilt-%s-%s.tar.xz", flavor, arch),
			platform: platformMap[arch],
			tags:     newHelperTagsList(prefix, "", arch, imageName, registryImage).asLatest(build.IsLatest()),
		})
	}

	if lo.Contains(flavorsSupportingPWSH, flavor) {
		builds.data.helperImages = append(builds.data.helperImages, helperBuild{
			archive:  fmt.Sprintf("out/helper-images/prebuilt-%s-x86_64-pwsh.tar.xz", flavor),
			platform: platformMap["x86_64"],
			tags:     newHelperTagsList(prefix, "-pwsh", "x86_64", imageName, registryImage).asLatest(build.IsLatest()),
		})
	}

	return builds
}

func ReleaseHelper(blueprint build.TargetBlueprint[build.Component, build.Component, blueprintData], publish bool) error {
	env := blueprint.Env()
	builder := docker.NewBuilder(
		env.Value(docker.Host),
		env.Value(docker.CertPath),
	)

	logout, err := builder.Login(
		env.Value(ci.RegistryUser),
		env.Value(ci.RegistryPassword),
		env.Value(ci.Registry),
	)
	if err != nil {
		return err
	}
	defer logout()

	for _, build := range blueprint.Data().helperImages {
		if err := releaseImageTags(
			builder,
			build,
			publish,
		); err != nil {
			return err
		}
	}

	if err := releaseImageManifests(blueprint); err != nil {
		return err
	}

	return nil
}

func releaseImageTags(builder *docker.Builder, build helperBuild, publish bool) error {
	baseTag := build.tags.revisionTag()
	versionTag := build.tags.versionTag()
	latestTag, isLatest := build.tags.latestTag()

	if err := builder.Import(build.archive, baseTag, build.platform, helperImageOverrideEntrypoint); err != nil {
		return err
	}

	if err := builder.Tag(baseTag, versionTag); err != nil {
		return err
	}

	if isLatest {
		if err := builder.Tag(baseTag, latestTag); err != nil {
			return err
		}
	}

	if !publish {
		return nil
	}

	tagsToPush := []string{baseTag, versionTag}
	if isLatest {
		tagsToPush = append(tagsToPush, latestTag)
	}

	for _, tag := range tagsToPush {
		if err := builder.Push(tag); err != nil {
			return err
		}
	}

	return nil
}

func releaseImageManifests(blueprint build.TargetBlueprint[build.Component, build.Component, blueprintData]) error {
	// TODO: this isn't entirely correct right now as it doesn't specify a variant
	manifestArchs := lo.Map(blueprint.Data().helperImages, func(build helperBuild, _ int) string {
		return "linux/" + build.tags.arch
	})

	imageName := blueprint.Env().Value(helperImageName)
	registryImage := blueprint.Env().Value(ci.RegistryImage)

	// TODO: this probably doesn't cover all images, covers images from bleeding builds ATM
	manifestTemplate := fmt.Sprintf("%s/%s:%s-ARCH-%s", registryImage, imageName, blueprint.Data().prefix, build.Revision())

	manifestTag := blueprint.Data().manifestBuild.tags.manifestTag()

	// TODO: Using from-args can't work because of our x86_64 images, we should also push amd64 images as aliases
	// After that we'll be able to use the from-args approach and the direct platform of each helperBuild
	return docker.ManifestTool().
		Platforms(manifestArchs).
		Template(manifestTemplate).
		Target(manifestTag).
		Push()
}
