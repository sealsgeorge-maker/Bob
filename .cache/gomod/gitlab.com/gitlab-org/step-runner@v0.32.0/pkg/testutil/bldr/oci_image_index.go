package bldr

import (
	"archive/tar"
	"os"
	"testing"

	"github.com/containerd/platforms"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/layout"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/types"
	"github.com/stretchr/testify/require"
)

var thisPlatform = platforms.DefaultSpec()

var thisV1Platform = &v1.Platform{
	OS:           thisPlatform.OS,
	Architecture: thisPlatform.Architecture,
	Variant:      thisPlatform.Variant,
	OSVersion:    thisPlatform.OSVersion,
	OSFeatures:   thisPlatform.OSFeatures,
	Features:     nil,
}

type platformImg struct {
	platform *v1.Platform
	image    v1.Image
}

type OCIImageIndexBuilder struct {
	t              *testing.T
	platformImages []platformImg
	version        string
}

func OCIImageIndex(t *testing.T) *OCIImageIndexBuilder {
	return &OCIImageIndexBuilder{
		t:              t,
		platformImages: []platformImg{},
		version:        "1.0.0",
	}
}

func (b *OCIImageIndexBuilder) WithPlatformImage(platform *v1.Platform, image v1.Image) *OCIImageIndexBuilder {
	b.platformImages = append(b.platformImages, platformImg{platform: platform, image: image})

	return b
}

func (b *OCIImageIndexBuilder) WithImageForThisPlatform(img v1.Image) *OCIImageIndexBuilder {
	return b.WithPlatformImage(OCIPlatform.ThisPlatform, img)
}

func (b *OCIImageIndexBuilder) WithVersion(version string) *OCIImageIndexBuilder {
	b.version = version
	return b
}

func (b *OCIImageIndexBuilder) makeIndex() v1.ImageIndex {
	var index v1.ImageIndex
	index = empty.Index

	if b.version != "" {
		annotations := map[string]string{"org.opencontainers.image.version": b.version}
		index = mutate.Annotations(index, annotations).(v1.ImageIndex)
	}

	// provide a default so that tests don't have to
	// added here so that a test that calls WithImage doesn't get an image index that contains the default image
	if len(b.platformImages) == 0 {
		b.platformImages = append(b.platformImages, platformImg{
			platform: thisV1Platform,
			image:    OCIImage(b.t).Build(),
		})
	}

	for _, platImg := range b.platformImages {
		index = mutate.AppendManifests(index, mutate.IndexAddendum{
			Add: platImg.image,
			Descriptor: v1.Descriptor{
				MediaType: types.OCIManifestSchema1,
				Platform:  platImg.platform,
			},
		})
	}

	return index
}

func (b *OCIImageIndexBuilder) Build() v1.ImageIndex {
	return b.makeIndex()
}

func (b *OCIImageIndexBuilder) Tar() (v1.ImageIndex, string) {
	pathDir := b.t.TempDir()

	index := b.makeIndex()

	_, err := layout.Write(pathDir, index)
	require.NoError(b.t, err)
	defer func() { _ = os.RemoveAll(pathDir) }()

	tarFile, err := os.CreateTemp(b.t.TempDir(), "test-*.txt")
	require.NoError(b.t, err)
	defer func() { _ = tarFile.Close() }()

	tw := tar.NewWriter(tarFile)
	defer func() { _ = tw.Close() }()

	err = tw.AddFS(os.DirFS(pathDir))
	require.NoError(b.t, err)
	require.NoError(b.t, tw.Close())
	require.NoError(b.t, tarFile.Close())

	return index, tarFile.Name()
}

func (b *OCIImageIndexBuilder) BuildOCILayout() (v1.ImageIndex, string) {
	tempDir := b.t.TempDir()
	layoutPath, err := layout.Write(tempDir, empty.Index)
	require.NoError(b.t, err)

	index := b.makeIndex()

	manifest, err := index.RawManifest()
	require.NoError(b.t, err)

	err = layoutPath.WriteFile("index.json", manifest, 0o644)
	require.NoError(b.t, err)

	return index, tempDir
}

var OCIPlatform = struct {
	LinuxAMD64   *v1.Platform
	Linux386     *v1.Platform
	LinuxARM64v8 *v1.Platform
	LinuxARM64v7 *v1.Platform
	LinuxARM64   *v1.Platform
	WindowsAMD64 *v1.Platform
	Generic      *v1.Platform
	ThisPlatform *v1.Platform
}{
	LinuxAMD64:   &v1.Platform{OS: "linux", Architecture: "amd64"},
	Linux386:     &v1.Platform{OS: "linux", Architecture: "386"},
	LinuxARM64v8: &v1.Platform{OS: "linux", Architecture: "arm64", Variant: "v8"},
	LinuxARM64v7: &v1.Platform{OS: "linux", Architecture: "arm64", Variant: "v7"},
	LinuxARM64:   &v1.Platform{OS: "linux", Architecture: "arm64"},
	WindowsAMD64: &v1.Platform{OS: "windows", Architecture: "amd64", OSVersion: "10.0.26100.2894"},
	Generic:      &v1.Platform{OS: "generic", Architecture: "generic"},
	ThisPlatform: thisV1Platform,
}
