package promote

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/proto"

	"gitlab.com/gitlab-org/step-runner/dist/steps/step/oci/internal"
	"gitlab.com/gitlab-org/step-runner/dist/steps/step/oci/internal/promote"
	"gitlab.com/gitlab-org/step-runner/dist/steps/step/oci/internal/promote/remote"
)

func Spec() *proto.Spec {
	return &proto.Spec{
		Spec: &proto.Spec_Content{
			Inputs: map[string]*proto.Spec_Content_Input{
				"archive": {
					Type:      proto.ValueType_string,
					Sensitive: false,
				},
				"to_repository": {
					Type:      proto.ValueType_string,
					Sensitive: false,
				},
			},
		},
	}
}

func Run(ctx context.Context, stepsCtx *runner.StepsContext) error {
	stepImageDir, err := os.MkdirTemp(os.TempDir(), internal.FunctionTempDir)
	if err != nil {
		return fmt.Errorf("creating function image dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(stepImageDir) }()

	archive, toRepo, err := getInputs(stepsCtx)
	if err != nil {
		return fmt.Errorf("parsing step inputs: %w", err)
	}

	imageIndex, version, err := internal.NewStepImageArchive(archive).Unpack(ctx, stepImageDir)
	if err != nil {
		return err
	}

	toImageRef, err := promote.ParseRemoteImageRef(toRepo, version.String())
	if err != nil {
		return fmt.Errorf("remote repository reference: %w", err)
	}

	exists, err := remote.RefExists(ctx, toImageRef.MajorMinorPatch(), stepsCtx.LookupEnv)
	if err != nil {
		return err
	}
	if exists {
		return fmt.Errorf("version %s: already exists, will not overwrite", version)
	}

	tags, err := remote.ListTags(ctx, toImageRef.Repository(), stepsCtx.LookupEnv)
	if err != nil {
		return err
	}

	toRefs, err := toImageRef.SemVerRefs(ctx, tags)
	if err != nil {
		return err
	}

	return remote.Push(ctx, imageIndex, stepsCtx.LookupEnv, toRefs...)
}

func getInputs(stepsCtx *runner.StepsContext) (string, string, error) {
	archive, err1 := stepsCtx.GetInput("archive", runner.KindString)
	toRepo, err2 := stepsCtx.GetInput("to_repository", runner.KindString)

	if err := errors.Join(err1, err2); err != nil {
		return "", "", err
	}

	return filepath.Join(stepsCtx.ProjectDir(), archive.GetStringValue()), toRepo.GetStringValue(), nil
}
