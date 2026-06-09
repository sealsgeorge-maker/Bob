package oci

import (
	"context"
	"fmt"

	"github.com/google/go-containerregistry/pkg/name"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"
)

type ImageStore interface {
	Fetch(context.Context, LookupValue, name.Reference) (string, error)
}

type VersionLookup interface {
	Version(context.Context, LookupValue, name.Reference) (*Version, error)
}

type Client struct {
	store         ImageStore
	versionLookup VersionLookup
}

func NewClient(imageStore ImageStore, versionLookup VersionLookup) *Client {
	return &Client{
		store:         imageStore,
		versionLookup: versionLookup,
	}
}

func (c *Client) Pull(ctx context.Context, lookupEnv LookupValue, ref name.Reference) (string, error) {
	ref, err := c.fullyQualify(ctx, lookupEnv, ref)
	if err != nil {
		return "", err
	}

	return c.store.Fetch(ctx, lookupEnv, ref)
}

func (c *Client) fullyQualify(ctx context.Context, lookupEnv LookupValue, ref name.Reference) (name.Reference, error) {
	if IsSemver(ref.Identifier()) {
		log.Debug(ctx, "tag is already fully qualified as major.minor.patch(-rc)", "tag", ref.Identifier())

		return ref, nil
	}

	log.Debug(ctx, "tag is not fully qualified as major.minor.patch(-rc), lookup from remote", "tag", ref.Identifier())

	version, err := c.versionLookup.Version(ctx, lookupEnv, ref)
	if err != nil {
		return nil, fmt.Errorf("determining function version: %w", err)
	}

	log.Debug(ctx, "retrieved fully qualified tag", "tag", ref.Identifier())
	return ref.Context().Tag(version.String()), nil
}
