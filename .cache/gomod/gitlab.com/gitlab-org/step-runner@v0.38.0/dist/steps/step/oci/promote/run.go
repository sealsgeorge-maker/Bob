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

func Run(ctx context.Context, builtinCtx runner.BuiltinContext) error {
	stepImageDir, err := os.MkdirTemp(os.TempDir(), internal.FunctionTempDir)
	if err != nil {
		return fmt.Errorf("creating function image dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(stepImageDir) }()

	archive, toRepo, err := getInputs(builtinCtx)
	if err != nil {
		return fmt.Errorf("parsing step inputs: %w", err)
	}

	cancelCtx, cancel := builtinCtx.ListenCancel(ctx)
	defer cancel()

	imageIndex, version, err := internal.NewStepImageArchive(archive).Unpack(cancelCtx, stepImageDir)
	if err != nil {
		return err
	}

	toImageRef, err := promote.ParseRemoteImageRef(toRepo, version.String())
	if err != nil {
		return fmt.Errorf("remote repository reference: %w", err)
	}

	exists, err := remote.RefExists(cancelCtx, toImageRef.MajorMinorPatch(), builtinCtx.LookupEnv)
	if err != nil {
		return err
	}
	if exists {
		return fmt.Errorf("version %s: already exists, will not overwrite", version)
	}

	tags, err := remote.ListTags(cancelCtx, toImageRef.Repository(), builtinCtx.LookupEnv)
	if err != nil {
		return err
	}

	toRefs, err := toImageRef.SemVerRefs(cancelCtx, tags)
	if err != nil {
		return err
	}

	return remote.Push(cancelCtx, imageIndex, builtinCtx.LookupEnv, toRefs...)
}

func getInputs(builtinCtx runner.BuiltinContext) (string, string, error) {
	archive, err1 := builtinCtx.GetInput("archive", runner.KindString)
	toRepo, err2 := builtinCtx.GetInput("to_repository", runner.KindString)

	if err := errors.Join(err1, err2); err != nil {
		return "", "", err
	}

	return filepath.Join(builtinCtx.ProjectDir(), archive.GetStringValue()), toRepo.GetStringValue(), nil
}
