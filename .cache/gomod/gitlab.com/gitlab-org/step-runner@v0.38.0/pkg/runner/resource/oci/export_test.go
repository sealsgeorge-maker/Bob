package oci

import (
	"context"

	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
)

var PathReplacer = pathReplacer

func (ris *RemoteImageStore) FetchImage(ctx context.Context, lookupEnv LookupValue, ref name.Reference) (v1.Image, error) {
	return ris.fetch(ctx, lookupEnv, ref)
}
