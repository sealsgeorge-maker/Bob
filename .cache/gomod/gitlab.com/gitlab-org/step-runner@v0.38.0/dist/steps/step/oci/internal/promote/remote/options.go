package remote

import (
	"context"

	remoteRepo "github.com/google/go-containerregistry/pkg/v1/remote"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"
)

func remoteOptions(ctx context.Context, envLookup oci.LookupValue) []remoteRepo.Option {
	return []remoteRepo.Option{
		remoteRepo.WithContext(ctx),
		remoteRepo.WithAuthFromKeychain(oci.NewAuthLookupKeychain(ctx, envLookup)),
	}
}
