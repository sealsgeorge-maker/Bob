package oci

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/containerd/platforms"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/safearchive/sanitizer"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"
)

var pathReplacer = strings.NewReplacer(
	":", string(os.PathSeparator), // tag
	"@", string(os.PathSeparator), // digest
	"../", string(os.PathSeparator), // path traversal
	"./", string(os.PathSeparator), // here
)

// The full, on-disk path to the extracted step image for the specific image reference. Assumes version is a valid
// semantic version or digest.
func makeStepPath(storeRootPath string, ref name.Reference) string {
	return filepath.Join(storeRootPath, sanitizer.SanitizePath(pathReplacer.Replace(ref.String())))
}

func WithPlatforms(v1Platforms ...*v1.Platform) func(*RemoteImageStore) {
	return func(ris *RemoteImageStore) {
		ris.platforms = make([]platforms.Platform, len(v1Platforms))

		for i := range v1Platforms {
			ris.platforms[i] = ConvertPlatformV1ToCtrd(v1Platforms[i])
		}
	}
}

// RemoteImageStore downloads and extract OCI images. The path is composed from the image reference and is rooted at
// `storePath`. There's no caching or cleanup.
type RemoteImageStore struct {
	storePath string
	platforms []platforms.Platform
}

func NewRemoteImageStore(storePath string, options ...func(*RemoteImageStore)) *RemoteImageStore {
	ris := RemoteImageStore{
		storePath: storePath,
		platforms: []platforms.Platform{platforms.DefaultSpec(), {OS: "generic", Architecture: "generic"}},
	}

	for _, opt := range options {
		opt(&ris)
	}

	return &ris
}

func (ris *RemoteImageStore) remoteOptions(ctx context.Context, lookupEnv LookupValue) []remote.Option {
	return []remote.Option{
		remote.WithContext(ctx),
		remote.WithAuthFromKeychain(NewAuthLookupKeychain(ctx, lookupEnv)),
	}
}

func (ris *RemoteImageStore) Fetch(ctx context.Context, lookupEnv LookupValue, ref name.Reference) (string, error) {
	image, err := ris.fetch(ctx, lookupEnv, ref)
	if err != nil {
		return "", err
	}

	stepPath := makeStepPath(ris.storePath, ref)
	if err := WriteImage(ctx, stepPath, ref.Name(), image); err != nil {
		return "", fmt.Errorf("writing function image: %w", err)
	}

	return stepPath, nil
}

func (ris *RemoteImageStore) fetch(ctx context.Context, lookupEnv LookupValue, ref name.Reference) (v1.Image, error) {
	im, idx, err := ris.indexManifest(ctx, lookupEnv, ref)
	if err != nil {
		return nil, err
	}

	v, err := versionFromAnnotation(im.Annotations)
	if err != nil {
		return nil, fmt.Errorf("getting version for image %s: %w", ref, err)
	}

	if !ris.versionSatisfiesReference(ref, v) {
		return nil, fmt.Errorf("annotated image version %s does not satisfy requested version %s", v, ref.Identifier())
	}

	manifest := FindManifestForPlatforms(ctx, ris.platforms, im.Manifests)

	if manifest == nil {
		return nil, fmt.Errorf("no image matching platform %s", DescribePlatforms(ris.platforms...))
	}

	log.Debug(ctx, "fetching image from registry", "digest", manifest.Digest, "platform", manifest.Platform)
	image, err := idx.Image(manifest.Digest)
	if err != nil {
		return nil, fmt.Errorf("fetching image for manifest %v: %w", manifest.Digest, err)
	}

	return image, nil
}

func (ris *RemoteImageStore) Version(ctx context.Context, lookupEnv LookupValue, ref name.Reference) (*Version, error) {
	im, _, err := ris.indexManifest(ctx, lookupEnv, ref)
	if err != nil {
		return nil, fmt.Errorf("fetching manifest for image %s: %w", ref, err)
	}

	v, err := versionFromAnnotation(im.Annotations)
	if err != nil {
		return nil, fmt.Errorf("getting version for image %s: %w", ref, err)
	}

	if !ris.versionSatisfiesReference(ref, v) {
		return nil, fmt.Errorf("annotated image version %s does not satisfy requested version %s", v, ref.Identifier())
	}

	return v, nil
}

func (ris *RemoteImageStore) versionSatisfiesReference(ref name.Reference, version *Version) bool {
	switch ref.(type) {
	case name.Digest:
		return true
	case name.Tag:
		if ref.Identifier() == "latest" {
			return true
		}
		return version.Satisfies(ref.Identifier())
	default:
		panic(fmt.Errorf("unrecognized reference type %T for reference %s", ref, ref))
	}
}

func (ris *RemoteImageStore) indexManifest(ctx context.Context, lookupEnv LookupValue, ref name.Reference) (*v1.IndexManifest, v1.ImageIndex, error) {
	options := ris.remoteOptions(ctx, lookupEnv)

	log.Debug(ctx, "fetching image index from registry", "ref", ref)
	idx, err := remote.Index(ref, options...)
	if err != nil {
		return nil, nil, fmt.Errorf("fetching index: %w", err)
	}

	indexManifest, err := idx.IndexManifest()
	if err != nil {
		return nil, nil, fmt.Errorf("getting index manifest for image %s: %w", ref, err)
	}

	return indexManifest, idx, nil
}

type annotations = map[string]string

func versionFromAnnotation(annotations annotations) (*Version, error) {
	if annotations == nil {
		return nil, fmt.Errorf("image has no annotations")
	}

	version, ok := annotations["org.opencontainers.image.version"]
	if !ok {
		return nil, fmt.Errorf("missing 'org.opencontainers.image.version' annotation")
	}

	return ParseSemanticVersion(version)
}

func WriteImage(ctx context.Context, path, refName string, image v1.Image) (writeErr error) {
	log.Debug(ctx, "writing function image", "image", refName, "path", path)

	if err := os.RemoveAll(path); err != nil {
		return fmt.Errorf("deleting path %s: %w", path, err)
	}

	if err := os.MkdirAll(path, 0o700); err != nil {
		return fmt.Errorf("creating path %s: %w", path, err)
	}

	defer func() {
		if writeErr != nil {
			if err := os.RemoveAll(path); err != nil {
				log.Warn(ctx, "failed to remove cache directory", "cache_dir", path, "err", err)
			}
		}
	}()

	layers, err := image.Layers()
	if err != nil {
		return fmt.Errorf("getting layers for OCI image: %w", err)
	}

	if err := NewDiskLayerWriter().Write(ctx, layers, path); err != nil {
		return fmt.Errorf("writing function image layers to path %s: %w", path, err)
	}

	return nil
}
