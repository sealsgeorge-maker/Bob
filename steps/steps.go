package steps

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"gitlab.com/gitlab-org/gitlab-runner/cache"
	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/step-runner/pkg/api/client"
	"gitlab.com/gitlab-org/step-runner/schema/v1"
	"gopkg.in/yaml.v2"

	"gitlab.com/fiveturns/cicdclient"
	"gitlab.com/gitlab-org/ci-cd/runner-tools/concrete/pkg/builder"
	"gitlab.com/gitlab-org/ci-cd/runner-tools/concrete/pkg/cacheprovider"
)

func Convert(build *common.Build) ([]byte, error) {
	if build.JobResponse.Run != "" {
		step := &schema.Step{}

		err := json.Unmarshal([]byte(build.JobResponse.Run), &step.Run)
		if err != nil {
			return nil, fmt.Errorf("unmarshalling steps %q: %w", build.JobResponse.Run, err)
		}

		return yaml.Marshal(step)
	}

	str := func(str string) *string {
		return &str
	}

	steps := []schema.Step{
		{
			Name:   str("install_git_hardcoded_alpine"),
			Script: str("apk add -u git 2>&1 > /dev/null"),
		},
		{
			Name: str("run"),
			Step: map[string]any{
				"oci": map[string]any{
					"registry":   "registry.gitlab.com",
					"repository": "gitlab-org/ci-cd/runner-tools/concrete",
					"tag":        "0.0.0-rc24",
				},
			},
		},
	}

	return yaml.Marshal(&schema.Step{Run: steps})
}

func NewRequest(build *common.Build) (*client.RunRequest, error) {
	steps, err := Convert(build)
	if err != nil {
		return nil, fmt.Errorf("could not convert job payload to steps payload: %w", err)
	}

	const stepsPreamble = "{}\n---\n"

	enc, _ := json.Marshal(build.JobResponse)
	var resp cicdclient.Spec
	json.Unmarshal(enc, &resp)

	ctx := context.Background()

	var opts []builder.Option

	opts = append(opts,
		builder.WithShell(build.Runner.Shell),
		builder.WithWorkingDir(build.FullProjectDir()),
		builder.WithCacheDir(build.CacheDir),
		builder.WithVariableProvider(build.GetAllVariables()),
		builder.WithCacheMaxArchiveSize(build.Runner.Cache.MaxUploadedArchiveSize),
		builder.WithCacheDownloadDescriptor(func(key string) (cacheprovider.Descriptor, error) {
			goCloudURL, err := cache.GetCacheGoCloudURL(ctx, build, key, false)
			if err != nil {
				return cacheprovider.Descriptor{}, err
			}

			if goCloudURL.URL != nil {
				return cacheprovider.Descriptor{
					URL: goCloudURL.URL.String(),
					Env: goCloudURL.Environment,
				}, err
			}

			if url := cache.GetCacheDownloadURL(ctx, build, key); url.URL != nil {
				return cacheprovider.Descriptor{
					URL:     url.URL.String(),
					Headers: url.Headers,
				}, nil
			}

			return cacheprovider.Descriptor{}, nil
		}),
		builder.WithCacheUploadDescriptor(func(key string) (cacheprovider.Descriptor, error) {
			goCloudURL, err := cache.GetCacheGoCloudURL(ctx, build, key, true)
			if err != nil {
				return cacheprovider.Descriptor{}, err
			}

			if goCloudURL.URL != nil {
				return cacheprovider.Descriptor{
					URL: goCloudURL.URL.String(),
					Env: goCloudURL.Environment,
				}, err
			}

			url := cache.GetCacheUploadURL(ctx, build, key, map[string]string{
				"cachekey": key,
			})
			if url.URL == nil {
				return cacheprovider.Descriptor{}, err
			}

			return cacheprovider.Descriptor{
				URL:     url.URL.String(),
				Headers: url.Headers,
			}, nil
		}),
	)

	concrete, err := builder.Build(resp, opts...)
	if err != nil {
		return nil, err
	}

	vars := build.GetCITLSVariables()
	vars = append(vars, common.JobVariable{
		Key:    "CI_CONCRETE_CONFIG",
		Value:  string(concrete),
		Public: true,
		File:   true,
	})

	return &client.RunRequest{
		Id:        strconv.FormatInt(build.ID, 10),
		WorkDir:   build.FullProjectDir(),
		BuildDir:  build.FullProjectDir(),
		Steps:     stepsPreamble + string(steps),
		Variables: addVariables(append(build.GetAllVariables(), vars...)),
	}, nil
}

var variablesToOmit = map[string]bool{
	"STEPS":               true,
	"FF_USE_NATIVE_STEPS": true,
}

func addVariables(vars common.JobVariables) []client.Variable {
	result := make([]client.Variable, 0, len(vars))
	for _, v := range vars {
		if variablesToOmit[v.Key] {
			continue
		}

		result = append(result, client.Variable{
			Key:    v.Key,
			Value:  v.Value,
			File:   v.File,
			Masked: v.Masked,
		})
	}
	return result
}
