package resource

import (
	"context"
	"fmt"

	"gitlab.com/gitlab-org/step-runner/pkg/internal/expression"
	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"
)

// OCI knows how to load a step resource from an OCI repository
type OCI struct {
	registry   string
	repository string
	tag        string
	stepDir    string
	filename   string
	ociClient  *oci.Client
}

func NewOCI(ociClient *oci.Client, registry, repository, tag, stepDir, filename string) *OCI {
	return &OCI{
		registry:   registry,
		repository: repository,
		tag:        tag,
		stepDir:    stepDir,
		filename:   filename,
		ociClient:  ociClient,
	}
}

func (r *OCI) Fetch(ctx context.Context, view *expression.InterpolationContext) (*runner.FunctionDescriptor, error) {
	descriptor, err := r.fetch(ctx, view)
	if err != nil {
		return nil, fmt.Errorf("fetching oci func: %w", err)
	}

	return descriptor, nil
}

func (r *OCI) fetch(ctx context.Context, view *expression.InterpolationContext) (*runner.FunctionDescriptor, error) {
	registry, err := expression.ExpandString(view, r.registry)
	if err != nil {
		return nil, fmt.Errorf("expand registry: %w", err)
	}

	repository, err := expression.ExpandString(view, r.repository)
	if err != nil {
		return nil, fmt.Errorf("expand repository: %w", err)
	}

	tag, err := expression.ExpandString(view, r.tag)
	if err != nil {
		return nil, fmt.Errorf("expand tag: %w", err)
	}

	remoteImgRef, err := oci.ParseNamedReference(registry, repository, tag)
	if err != nil {
		return nil, err
	}

	log.Debug(ctx, "fetching function using oci registry", "ref", remoteImgRef.String())

	downloadDir, err := r.ociClient.Pull(ctx, view.LookupEnv, remoteImgRef)
	if err != nil {
		return nil, err
	}

	log.Debug(ctx, "fetched step from oci registry", "ref", remoteImgRef.String())
	return NewFile(downloadDir, r.stepDir, r.filename).Fetch(ctx, view)
}
