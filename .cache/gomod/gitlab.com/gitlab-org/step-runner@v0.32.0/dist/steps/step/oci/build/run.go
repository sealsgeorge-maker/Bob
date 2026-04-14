package build

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/proto"

	"gitlab.com/gitlab-org/step-runner/dist/steps/step/oci/internal"
	"gitlab.com/gitlab-org/step-runner/dist/steps/step/oci/internal/build"
)

func Spec() *proto.Spec {
	return &proto.Spec{
		Spec: &proto.Spec_Content{
			Inputs: map[string]*proto.Spec_Content_Input{
				"version": {
					Type:      proto.ValueType_string,
					Sensitive: false,
				},
				"common": {
					Type:      proto.ValueType_struct,
					Default:   structpb.NewStructValue(nil),
					Sensitive: false,
				},
				"platforms": {
					Type:      proto.ValueType_struct,
					Sensitive: false,
				},
			},

			Outputs: map[string]*proto.Spec_Content_Output{
				"digest": {
					Type:      proto.ValueType_struct,
					Sensitive: false,
				},
				"archive": {
					Type:      proto.ValueType_struct,
					Sensitive: false,
				},
				"version": {
					Type:      proto.ValueType_string,
					Sensitive: false,
				},
			},
		},
	}
}

func Run(ctx context.Context, stepsCtx *runner.StepsContext) error {
	projectDir := stepsCtx.ProjectDir()

	stepImageDir, err := os.MkdirTemp(os.TempDir(), internal.FunctionTempDir)
	if err != nil {
		return fmt.Errorf("creating function image dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(stepImageDir) }()

	factory, err := build.NewStepImageFactory(stepImageDir)
	if err != nil {
		return err
	}

	version, common, platform, err := getInputs(stepsCtx, Spec().Spec.Inputs)
	if err != nil {
		return fmt.Errorf("parsing step inputs: %w", err)
	}

	stepImage, err := factory.Create(ctx, version, common, platform)
	if err != nil {
		return err
	}

	tarFilePath := filepath.Join(projectDir, internal.ArchiveName)

	archive, archiveInfo, err := internal.NewStepImageArchive(tarFilePath).Pack(ctx, stepImageDir)
	if err != nil {
		return err
	}

	log.Info(ctx, "built function image archive", "file", archive, "size", archiveInfo.Size())

	return build.NewOutputs(stepsCtx.View().OutputFile).Write(stepImage, version, archive, archiveInfo)
}

func getInputs(stepsCtx *runner.StepsContext, inputSpec map[string]*proto.Spec_Content_Input) (*oci.Version, build.Artifacts, build.Artifacts, error) {
	version, err := stepsCtx.GetInput("version", runner.KindString)
	if err != nil {
		return nil, nil, nil, err
	}
	commonPB, err := stepsCtx.GetInputWithDefault("common", runner.KindStruct, inputSpec)
	if err != nil {
		return nil, nil, nil, err
	}

	platformPB, err := stepsCtx.GetInput("platforms", runner.KindStruct)
	if err != nil {
		return nil, nil, nil, err
	}

	commonJSON, err := commonPB.GetStructValue().MarshalJSON()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("parsing common input: %w", err)
	}

	platformJSON, err := platformPB.GetStructValue().MarshalJSON()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("parsing platforms input: %w", err)
	}

	ver, err := oci.ParseSemanticVersion(version.GetStringValue())
	if err != nil {
		return nil, nil, nil, err
	}

	common, err := build.ParseCommon(string(commonJSON), stepsCtx.ProjectDir())
	if err != nil {
		return nil, nil, nil, fmt.Errorf("parsing common input: %w", err)
	}

	platform, err := build.ParsePlatforms(string(platformJSON), stepsCtx.ProjectDir())
	if err != nil {
		return nil, nil, nil, fmt.Errorf("parsing platforms input: %w", err)
	}

	return ver, common, platform, nil
}
