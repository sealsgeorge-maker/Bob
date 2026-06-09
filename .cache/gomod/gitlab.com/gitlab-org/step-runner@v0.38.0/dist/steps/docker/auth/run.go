package auth

import (
	"context"
	"fmt"

	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/proto"

	"gitlab.com/functions/docker/auth"
)

func Spec() *proto.Spec {
	return &proto.Spec{
		Spec: &proto.Spec_Content{
			Inputs: map[string]*proto.Spec_Content_Input{
				"registry": {
					Type:    proto.ValueType_string,
					Default: structpb.NewStringValue(""),
				},
				"username": {
					Type:    proto.ValueType_string,
					Default: structpb.NewStringValue(""),
				},
				"password": {
					Type:      proto.ValueType_string,
					Default:   structpb.NewStringValue(""),
					Sensitive: true,
				},
				"helper_name": {
					Type:    proto.ValueType_string,
					Default: structpb.NewStringValue(""),
				},
				"store_name": {
					Type:    proto.ValueType_string,
					Default: structpb.NewStringValue(""),
				},
				"config_file": {
					Type:    proto.ValueType_string,
					Default: structpb.NewStringValue(""),
				},
			},

			Outputs: map[string]*proto.Spec_Content_Output{
				"auth": {
					Type: proto.ValueType_struct,
				},
			},
		},
	}
}

func Run(_ context.Context, builtinCtx runner.BuiltinContext) error {
	params, err := getInputs(builtinCtx, Spec().Spec.Inputs)
	if err != nil {
		return fmt.Errorf("parsing step inputs: %w", err)
	}
	params.OutputFile = builtinCtx.GetOutputFile()
	params.ExportFile = builtinCtx.GetExportFile()
	return auth.Run(params)
}

func getInputs(builtinCtx runner.BuiltinContext, inputSpec map[string]*proto.Spec_Content_Input) (auth.Params, error) {
	get := func(name string) (string, error) {
		v, err := builtinCtx.GetInputWithDefault(name, runner.KindString, inputSpec)
		if err != nil {
			return "", fmt.Errorf("getting input %q: %w", name, err)
		}
		return v.GetStringValue(), nil
	}

	registry, err := get("registry")
	if err != nil {
		return auth.Params{}, err
	}
	username, err := get("username")
	if err != nil {
		return auth.Params{}, err
	}
	password, err := get("password")
	if err != nil {
		return auth.Params{}, err
	}
	helperName, err := get("helper_name")
	if err != nil {
		return auth.Params{}, err
	}
	storeName, err := get("store_name")
	if err != nil {
		return auth.Params{}, err
	}
	configFile, err := get("config_file")
	if err != nil {
		return auth.Params{}, err
	}

	return auth.Params{
		Registry:   registry,
		Username:   username,
		Password:   password,
		HelperName: helperName,
		StoreName:  storeName,
		ConfigPath: configFile,
	}, nil
}
