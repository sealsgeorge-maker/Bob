package oci

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/google/go-containerregistry/pkg/name"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"
)

// CachedImageStore caches complete OCI images (not individual layers), and does so only for fully qualified image references.
// A fully qualified image reference has either a digest or a tag with major.minor.patch (and optionally release)
// components. Image refs with only major, major.minor, or `latest` tags are not cached.
// Note: there is no cache expiration/eviction yet.
type CachedImageStore struct {
	storePath string
	remote    ImageStore
}

func NewCachedImageStore(remote ImageStore, storePath string) *CachedImageStore {
	cis := CachedImageStore{
		storePath: storePath,
		remote:    remote,
	}

	return &cis
}

func (cis *CachedImageStore) stepExists(stepPath string) bool {
	_, err := os.Stat(stepPath)
	return err == nil
}

func (cis *CachedImageStore) Fetch(ctx context.Context, lookupEnv LookupValue, ref name.Reference) (string, error) {
	stepPath := makeStepPath(cis.storePath, ref)

	if cis.stepExists(stepPath) {
		log.Debug(ctx, "image found in cache: using cached version", "image", ref, "path", stepPath)
		return stepPath, nil
	}

	log.Debug(ctx, "image not found in cache: downloading...", "image", ref)

	path, err := cis.remote.Fetch(ctx, lookupEnv, ref)
	if err != nil {
		return "", err
	}

	if err := cis.move(path, stepPath); err != nil {
		return "", err
	}
	return stepPath, nil
}

func (cis *CachedImageStore) move(src, dest string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return fmt.Errorf("creating path %s: %w", filepath.Dir(dest), err)
	}

	if err := os.Rename(src, dest); err != nil {
		return err
	}
	return nil
}
