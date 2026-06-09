package remote

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"
)

// ListTags lists the tags for the repository
// For example, for registry.gitlab.com/gitlab-org/gitlab-runner it will return v17.7.0, v17.7.1, v17.8.0, v17.8.1, etc
// No tags are returned if the repository is not found
func ListTags(ctx context.Context, repository name.Repository, lookupValue oci.LookupValue) ([]string, error) {
	log.Debug(ctx, "listing tags", "repository", repository.String())

	tags, err := remote.List(repository, remoteOptions(ctx, lookupValue)...)
	if err != nil {
		if isErrorNameUnknown(err) {
			log.Debug(ctx, "no tags, repository not found")
			return []string{}, nil
		}

		return nil, fmt.Errorf("listing tags: %w", err)
	}

	if log.IsDebugMode(ctx) {
		for chunk := range slices.Chunk(tags, 20) {
			log.Debug(ctx, "tags", "tags", strings.Join(chunk, ","))
		}

		if len(tags) == 0 {
			log.Debug(ctx, "no tags")
		}
	}

	return tags, nil
}

func isErrorNameUnknown(err error) bool {
	for err != nil {
		var transportErr *transport.Error

		if errors.As(err, &transportErr) {
			for _, diagnostic := range transportErr.Errors {
				if diagnostic.Code == transport.NameUnknownErrorCode {
					return true
				}
			}
		}

		err = errors.Unwrap(err)
	}

	return false
}
