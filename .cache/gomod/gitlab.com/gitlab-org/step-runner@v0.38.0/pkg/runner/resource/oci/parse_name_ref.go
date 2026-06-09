package oci

import (
	"fmt"
	"path"

	"github.com/google/go-containerregistry/pkg/name"
)

func ParseNamedReference(registry, repository, tag string) (name.Reference, error) {
	repository = path.Join(registry, repository)

	imgRefTag, tagErr := name.ParseReference(fmt.Sprintf("%s:%s", repository, tag))
	if tagErr == nil {
		return imgRefTag, nil
	}

	digestImgRef, digestErr := name.ParseReference(fmt.Sprintf("%s@%s", repository, tag))
	if digestErr == nil {
		return digestImgRef, nil
	}

	return nil, tagErr
}
