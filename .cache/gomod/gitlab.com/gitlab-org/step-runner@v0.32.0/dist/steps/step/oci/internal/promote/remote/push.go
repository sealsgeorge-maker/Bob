package remote

import (
	"context"
	"fmt"

	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	remoteRepo "github.com/google/go-containerregistry/pkg/v1/remote"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"
)

func Push(ctx context.Context, imgIndex v1.ImageIndex, lookupValue oci.LookupValue, imgRefs ...name.Reference) error {
	for _, imgRef := range imgRefs {
		if err := pushImageIndex(ctx, imgIndex, lookupValue, imgRef); err != nil {
			return fmt.Errorf("pushing image index %s failed: %w", imgRef, err)
		}
	}

	return nil
}

func pushImageIndex(ctx context.Context, imgIndex v1.ImageIndex, lookupValue oci.LookupValue, imgRef name.Reference) error {
	digest, err := imgIndex.Digest()
	if err != nil {
		return fmt.Errorf("getting digest of image index: %w", err)
	}

	log.Debug(ctx, "pushing image index", "digest", digest.String(), "ref", imgRef.Name())

	err = remoteRepo.WriteIndex(imgRef, imgIndex, remoteOptions(ctx, lookupValue)...)
	if err != nil {
		return fmt.Errorf("push index image: %w", err)
	}

	log.Info(ctx, "pushed image index", "ref", imgRef.Name())
	return nil
}
