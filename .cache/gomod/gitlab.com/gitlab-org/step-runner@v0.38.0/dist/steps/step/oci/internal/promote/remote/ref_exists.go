package remote

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/go-containerregistry/pkg/name"
	remoteRepo "github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"
)

func RefExists(ctx context.Context, imgRef name.Reference, lookupValue oci.LookupValue) (bool, error) {
	log.Debug(ctx, "checking if image exists", "ref", imgRef.Name())

	descriptor, err := remoteRepo.Head(imgRef, remoteOptions(ctx, lookupValue)...)

	var terr *transport.Error
	if errors.As(err, &terr) && terr.StatusCode == http.StatusNotFound {
		log.Debug(ctx, "image not found", "ref", imgRef.Name())
		return false, nil
	}

	if err != nil {
		return false, fmt.Errorf("checking if image exists: %w", err)
	}

	if descriptor == nil {
		return false, fmt.Errorf("checking if image exists: missing image descriptor")
	}

	log.Debug(ctx, "image exists", "ref", imgRef.Name())
	return true, nil
}
