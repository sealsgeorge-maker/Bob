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

func Run(ctx context.Context, builtinCtx runner.BuiltinContext) error {
	projectDir := builtinCtx.ProjectDir()

	stepImageDir, err := os.MkdirTemp(os.TempDir(), internal.FunctionTempDir)
	if err != nil {
		return fmt.Errorf("creating function image dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(stepImageDir) }()

	factory, err := build.NewStepImageFactory(stepImageDir)
	if err != nil {
		return err
	}

	version, common, platform, err := getInputs(builtinCtx, Spec().Spec.Inputs)
	if err != nil {
		return fmt.Errorf("parsing step inputs: %w", err)
	}

	cancelCtx, cancel := builtinCtx.ListenCancel(ctx)
	defer cancel()

	stepImage, err := factory.Create(cancelCtx, version, common, platform)
	if err != nil {
		return err
	}

	tarFilePath := filepath.Join(projectDir, internal.ArchiveName)

	archive, archiveInfo, err := internal.NewStepImageArchive(tarFilePath).Pack(cancelCtx, stepImageDir)
	if err != nil {
		return err
	}

	log.Info(ctx, "built function image archive", "file", archive, "size", archiveInfo.Size())

	return build.NewOutputs(builtinCtx.GetOutputFile()).Write(stepImage, version, archive, archiveInfo)
}

func getInputs(builtinCtx runner.BuiltinContext, inputSpec map[string]*proto.Spec_Content_Input) (*oci.Version, build.Artifacts, build.Artifacts, error) {
	version, err := builtinCtx.GetInput("version", runner.KindString)
	if err != nil {
		return nil, nil, nil, err
	}
	commonPB, err := builtinCtx.GetInputWithDefault("common", runner.KindStruct, inputSpec)
	if err != nil {
		return nil, nil, nil, err
	}

	platformPB, err := builtinCtx.GetInput("platforms", runner.KindStruct)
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

	common, err := build.ParseCommon(string(commonJSON), builtinCtx.ProjectDir())
	if err != nil {
		return nil, nil, nil, fmt.Errorf("parsing common input: %w", err)
	}

	platform, err := build.ParsePlatforms(string(platformJSON), builtinCtx.ProjectDir())
	if err != nil {
		return nil, nil, nil, fmt.Errorf("parsing platforms input: %w", err)
	}

	return ver, common, platform, nil
}
