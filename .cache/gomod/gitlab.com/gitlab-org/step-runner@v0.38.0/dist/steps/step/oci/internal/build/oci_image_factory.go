package build

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/layout"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/tarball"
	"github.com/google/go-containerregistry/pkg/v1/types"
	"github.com/google/safearchive/tar"
	"github.com/klauspost/compress/zstd"
	"github.com/opencontainers/go-digest"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"
)

const (
	StepsOCILayerZSTD types.MediaType = "application/vnd.gitlab.step.layer.v1.tar+zstd"
)

// OCIImageFactory creates OCI images and image indexes
// Images and images indexes are persisted to disk in the OCI Layout. This is an optimization to make it easy to tar later on.
// OCI Image Layout:
//
// .
// ├── oci-layout         # Specifies the layout version (e.g. { "imageLayoutVersion": "1.0.0" })
// ├── index.json         # References one or more image manifests (includes digest, size, and annotations)
// └── blobs
//
//	└── <algorithm>                // e.g., sha256/
//	    └── <digest>              // e.g., sha256:abcd... stored as blobs/sha256/abcd...
//
// The directory - blobs/<algorithm>/<digest> contains binary content referenced in the index or manifests. Examples include:
//   - Image manifests — lists layers and image config
//   - Image indexes — points to multiple platform-specific manifests
//   - Image configs — holds metadata like entrypoint, environment, and architecture
//   - Layers — tarball archives of the filesystem contents
//   - Non-distributable layers — layers that cannot be shared publicly (e.g., proprietary binaries)
//   - Additional artifacts — such as SBOMs, signatures, or custom metadata
//
// See https://specs.opencontainers.org/image-spec/image-layout/
type OCIImageFactory struct {
	layoutDir  string
	layoutPath layout.Path
}

type FSProvider interface {
	FS(context.Context) (fs.FS, func(), error)
	LogAttrs() []any
}

func NewOCIImageFactory(layoutDir string) (*OCIImageFactory, error) {
	layoutPath, err := layout.Write(layoutDir, empty.Index)
	if err != nil {
		return nil, fmt.Errorf("creating OCI image factory: creating empty oci layout: %w", err)
	}

	return &OCIImageFactory{
		layoutDir:  layoutDir,
		layoutPath: layoutPath,
	}, nil
}

func (f *OCIImageFactory) CreateImageIndex(createdAt time.Time, version *oci.Version, imagePlatforms ...PlatformImage) (v1.ImageIndex, error) {
	// build the image in memory
	annotations := map[string]string{
		"org.opencontainers.image.created": createdAt.UTC().Format(time.RFC3339),
		"org.opencontainers.image.version": version.String(),
	}

	index := mutate.Annotations(empty.Index, annotations).(v1.ImageIndex)
	index = mutate.IndexMediaType(index, types.OCIImageIndex)

	for _, imgPlatform := range imagePlatforms {
		index = mutate.AppendManifests(index, mutate.IndexAddendum{
			Add: imgPlatform.Image,
			Descriptor: v1.Descriptor{
				MediaType: types.OCIManifestSchema1,
				Platform:  imgPlatform.NormalizedPlatform(),
				// we could add artifact type here too, github.com/google/go-containerregistry does not support this
			},
		})
	}

	// persist the image index to the blobs directory. Walks children to persist them too
	if err := f.layoutPath.WriteIndex(index); err != nil {
		return nil, fmt.Errorf("build index: failed to persist index: %w", err)
	}

	// persist the image index manifest as index.json
	manifest, err := index.RawManifest()
	if err != nil {
		return nil, fmt.Errorf("build index: failed to retrieve manifest: %w", err)
	}

	if err := f.layoutPath.WriteFile("index.json", manifest, 0o644); err != nil {
		return nil, fmt.Errorf("build index: failed to write index.json: %w", err)
	}

	return index, nil
}

func (f *OCIImageFactory) CreateImage(ctx context.Context, createdAt time.Time, version *oci.Version, fsProviders ...FSProvider) (v1.Image, error) {
	layers, err := f.createLayers(ctx, fsProviders...)
	if err != nil {
		return nil, fmt.Errorf("creating image: %w", err)
	}

	// build the image in memory
	annotations := map[string]string{
		"org.opencontainers.image.created": createdAt.UTC().Format(time.RFC3339),
		"org.opencontainers.image.version": version.String(),
	}

	image := mutate.Annotations(empty.Image, annotations).(v1.Image)
	image = mutate.MediaType(image, types.OCIManifestSchema1)

	// technically, we should set artifact type here, however, it's unsupported by github.com/google/go-containerregistry
	// see https://github.com/opencontainers/image-spec/blob/fbb4662eb53b80bd38f7597406cf1211317768f0/manifest.md#guidelines-for-artifact-usage
	// as a fallback, the config media type should be set to the artifact type instead of using an "empty" media type
	// however, setting a custom config media type results in failing to push to a GitLab container registry

	image, err = mutate.ConfigFile(image, &v1.ConfigFile{})
	if err != nil {
		return nil, fmt.Errorf("build image: empty config: %w", err)
	}

	image, err = mutate.AppendLayers(image, layers...)
	if err != nil {
		return nil, fmt.Errorf("build image: appending layers: %w", err)
	}

	// persist the image to the blobs directory, includes manifest, config, layers (likely already persisted)
	// does not write the index.json, so this is only useful for exporting individual images
	if err := f.layoutPath.WriteImage(image); err != nil {
		return nil, fmt.Errorf("build image: persisting image to disk: %w", err)
	}

	return image, nil
}

func (f *OCIImageFactory) createLayers(ctx context.Context, fsProviders ...FSProvider) ([]v1.Layer, error) {
	layers := make([]v1.Layer, 0)

	for _, fsProvider := range fsProviders {
		layer, err := f.CreateLayer(ctx, fsProvider)
		if err != nil {
			return nil, fmt.Errorf("creating layer: %w", err)
		}

		layers = append(layers, layer)
	}

	return layers, nil
}

func (f *OCIImageFactory) CreateLayer(ctx context.Context, fsProvider FSProvider) (v1.Layer, error) {
	log.Debug(ctx, "adding files to layer", fsProvider.LogAttrs()...)

	files, cleanup, err := fsProvider.FS(ctx)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	if err := f.validateFileTypes(files); err != nil {
		return nil, fmt.Errorf("tar: cannot add non-regular file: %w", err)
	}

	return f.createLayer(files)
}

func (f *OCIImageFactory) validateFileTypes(files fs.FS) error {
	return fs.WalkDir(files, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		switch info.Mode() & fs.ModeType {
		case fs.ModeSymlink:
			return fmt.Errorf("symlink found at path: %s", path)
		case fs.ModeNamedPipe:
			return fmt.Errorf("named pipe found at path: %s", path)
		case fs.ModeSocket:
			return fmt.Errorf("socket found at path: %s", path)
		case fs.ModeDevice:
			return fmt.Errorf("device file found at path: %s", path)
		case fs.ModeCharDevice:
			return fmt.Errorf("character device found at path: %s", path)
		case fs.ModeIrregular:
			return fmt.Errorf("irregular file found at path: %s", path)
		default:
			return nil
		}
	})
}

func (f *OCIImageFactory) createLayer(files fs.FS) (v1.Layer, error) {
	tmpFile, err := os.CreateTemp(f.layoutDir, "layer-*.tmp")
	if err != nil {
		return nil, fmt.Errorf("creating temporary file: %w", err)
	}
	defer func() {
		_ = tmpFile.Close()
		_ = os.Remove(tmpFile.Name()) // always clean up temp file
	}()

	// Saving layers in the OCI layout makes it easier to tar later
	// Must be saved to blobs/sha256/<digest>, however, the digest is unknown until the layer has been compressed
	// Calculate the digest during compression, move archive to the correct location once known
	hash := sha256.New()
	encoder, err := zstd.NewWriter(io.MultiWriter(tmpFile, hash))
	if err != nil {
		return nil, fmt.Errorf("creating zstd writer: %w", err)
	}
	defer func() { _ = encoder.Close() }()

	tw := tar.NewWriter(encoder)
	defer func() { _ = tw.Close() }()

	err = tw.AddFS(files)
	if err != nil {
		return nil, fmt.Errorf("taring directory: %w", err)
	}

	if err := tw.Close(); err != nil {
		return nil, fmt.Errorf("closing tar writer: %w", err)
	}

	if err := encoder.Close(); err != nil {
		return nil, fmt.Errorf("closing zstd writer: %w", err)
	}

	if err := tmpFile.Close(); err != nil {
		return nil, fmt.Errorf("closing file: %w", err)
	}

	layerDigest := digest.NewDigestFromBytes(digest.SHA256, hash.Sum(nil))
	blobPath := filepath.Join(f.layoutDir, "blobs", "sha256", layerDigest.Hex())

	if err := os.MkdirAll(filepath.Dir(blobPath), 0o755); err != nil {
		return nil, fmt.Errorf("creating oci layout layer directory: %w", err)
	}

	// move the temp file to the correct location now that we know the digest
	if err := os.Rename(tmpFile.Name(), blobPath); err != nil {
		return nil, fmt.Errorf("moving layer tar to oci layout: %w", err)
	}

	return tarball.LayerFromFile(blobPath, tarball.WithMediaType(StepsOCILayerZSTD))
}
