package build

import (
	"context"
	"time"

	v1 "github.com/google/go-containerregistry/pkg/v1"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"
)

// StepImageFactory creates a step OCI image index with platform step OCI images
// Each OCI image has layers written for common files and platform specific files
type StepImageFactory struct {
	oci *OCIImageFactory
}

func NewStepImageFactory(stepImgDir string) (*StepImageFactory, error) {
	ociFactory, err := NewOCIImageFactory(stepImgDir)
	if err != nil {
		return nil, err
	}

	return &StepImageFactory{oci: ociFactory}, nil
}

func (f *StepImageFactory) Create(ctx context.Context, version *oci.Version, common, platformSpecific Artifacts) (v1.ImageIndex, error) {
	imagePlatforms := make([]PlatformImage, 0)
	createdAt := time.Now()

	for _, platform := range platformSpecific.Platforms() {
		log.Info(ctx, "building image", "platform", platform)

		artifacts := common.Add(platformSpecific.ForPlatform(platform))
		image, err := f.oci.CreateImage(ctx, createdAt, version, artifacts.Files()...)
		if err != nil {
			return nil, err
		}

		imagePlatforms = append(imagePlatforms, PlatformImage{Image: image, Platform: platform})
	}

	log.Info(ctx, "building image index")
	index, err := f.oci.CreateImageIndex(createdAt, version, imagePlatforms...)
	if err != nil {
		return nil, err
	}

	return index, nil
}
