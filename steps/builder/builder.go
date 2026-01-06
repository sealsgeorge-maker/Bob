package builder

import (
	"encoding/json"
	"errors"
	"path"
	"strconv"
	"strings"
	"time"

	"gitlab.com/fiveturns/cicdclient"
	"gitlab.com/fiveturns/cicdclient/spec"

	"gitlab.com/gitlab-org/gitlab-runner/steps/builder/variables"
	"gitlab.com/gitlab-org/gitlab-runner/steps/run"
	"gitlab.com/gitlab-org/gitlab-runner/steps/run/stages"
)

var (
	ErrCachePathTraversal = errors.New("cache path traversal")
)

func Build(meta cicdclient.Spec, options ...Option) ([]byte, error) {
	opts, err := newOptions(meta, options)
	if err != nil {
		return nil, err
	}

	b := builder{
		opts: opts,
		meta: meta,
	}

	creds := meta.JobCredentials()

	config := run.Config{
		WorkingDir:         opts.workingDir,
		CacheDir:           opts.cacheDir,
		ArchiverStagingDir: opts.archiverStagingDir,
		Shell:              opts.shell,
		Timeout:            time.Duration(b.meta.RunnerInfo.Timeout) * time.Second,
		ID:                 creds.GetID(),
		Token:              creds.GetToken(),
		BaseURL:            creds.GetBaseURL(),
		Env:                opts.variables.Env(),
	}

	config.GetSources = stages.GetSources{
		AllowGitFetch:     b.meta.AllowGitFetch,
		Checkout:          variables.DefaultBool(b.opts.variables, "GIT_CHECKOUT", true),
		MaxAttempts:       variables.DefaultIntClamp(b.opts.variables, "GET_SOURCES_ATTEMPTS", 5, 1, 10),
		SubmoduleStrategy: variables.Default(b.opts.variables, "GIT_SUBMODULE_STRATEGY", "none"),
		LFSDisabled:       variables.DefaultBool(b.opts.variables, "GIT_LFS_SKIP_SMUDGE", false),
		Depth:             b.meta.GitInfo.Depth,
		RepoURL:           b.meta.GitInfo.RepoURL,
		Refspecs:          b.meta.GitInfo.Refspecs,
		SHA:               b.meta.GitInfo.Sha,
	}

	for _, cache := range b.meta.Cache {
		if len(cache.Paths) == 0 && !cache.Untracked {
			continue
		}

		key, err := b.cacheKey(cache.Key)
		if err != nil {
			// todo: print warning
			continue
		}

		switch cache.Policy {
		case spec.CachePolicyUndefined, spec.CachePolicyPullPush, spec.CachePolicyPull:
			extract := stages.CacheExtract{
				Key:         key,
				Timeout:     variables.DefaultIntClamp(b.opts.variables, "CACHE_REQUEST_TIMEOUT", 10, 1, 120),
				Concurrency: variables.DefaultIntClamp(b.opts.variables, "FASTZIP_EXTRACTOR_CONCURRENCY", 0, 0, 128),
			}

			var err error
			if opts.cacheDownloadDescriptor != nil {
				extract.Descriptor, err = opts.cacheDownloadDescriptor(key)
				if err != nil {
					return nil, err
				}
			}

			config.CacheExtract = append(config.CacheExtract, extract)
		}

		switch cache.Policy {
		case spec.CachePolicyUndefined, spec.CachePolicyPullPush, spec.CachePolicyPush:
			archive := stages.CacheArchive{
				Key:              key,
				Untracked:        cache.Untracked,
				Paths:            cache.Paths,
				ArchiverFormat:   variables.Default(b.opts.variables, "CACHE_COMPRESSION_FORMAT", b.opts.cacheArchiveFormat),
				CompressionLevel: variables.Default(b.opts.variables, "CACHE_COMPRESSION_LEVEL", "default"),
				Timeout:          variables.DefaultIntClamp(b.opts.variables, "CACHE_REQUEST_TIMEOUT", 10, 1, 120),
				OnSuccess:        cache.When == "" || cache.When == spec.WhenAlways || cache.When == spec.WhenOnSuccess,
				OnFailure:        cache.When == spec.WhenAlways || cache.When == spec.WhenOnFailure,
			}

			var err error
			if opts.cacheUploadDescriptor != nil {
				archive.Descriptor, err = opts.cacheUploadDescriptor(key)
				if err != nil {
					return nil, err
				}
			}

			config.CacheArchive = append(config.CacheArchive, archive)
		}
	}

	for _, dep := range b.meta.Dependencies {
		if len(dep.ArtifactsFile.Filename) == 0 {
			continue
		}

		config.ArtifactExtract = append(config.ArtifactExtract, stages.ArtifactDownload{
			ID:               dep.ID,
			Token:            dep.Token,
			ArtifactName:     dep.Name,
			Filename:         dep.ArtifactsFile.Filename,
			DownloadAttempts: variables.DefaultIntClamp(b.opts.variables, "ARTIFACT_DOWNLOAD_ATTEMPTS", 1, 1, 10),
			Concurrency:      variables.DefaultIntClamp(b.opts.variables, "FASTZIP_EXTRACTOR_CONCURRENCY", 0, 0, 128),
		})
	}

	var after []stages.Step
	for _, step := range b.meta.Steps {
		if step.Name == spec.StepNameAfterScript {
			after = append(after, stages.Step{
				Step:         string(step.Name),
				Script:       step.Script,
				AllowFailure: true,
				OnSuccess:    true,
				OnFailure:    true,
			})
		} else {
			config.Steps = append(config.Steps, stages.Step{
				Step:         string(step.Name),
				Script:       step.Script,
				AllowFailure: step.AllowFailure,
				OnSuccess:    step.When == "" || step.When == spec.WhenAlways || step.When == spec.WhenOnSuccess,
				OnFailure:    step.When == spec.WhenAlways || step.When == spec.WhenOnFailure,
			})
		}
	}
	config.Steps = append(config.Steps, after...)

	for _, artifact := range b.meta.Artifacts {
		if len(artifact.Paths) == 0 && !artifact.Untracked {
			continue
		}

		config.ArtifactsArchive = append(config.ArtifactsArchive, stages.ArtifactUpload{
			Untracked:        artifact.Untracked,
			Paths:            artifact.Paths,
			Exclude:          artifact.Exclude,
			ArtifactName:     artifact.Name,
			ExpireIn:         artifact.ExpireIn,
			Format:           string(artifact.Format),
			CompressionLevel: variables.Default(b.opts.variables, "ARTIFACT_COMPRESSION_LEVEL", "default"),
			Type:             artifact.Type,
			OnSuccess:        artifact.When == "" || artifact.When == spec.WhenAlways || artifact.When == spec.WhenOnSuccess,
			OnFailure:        artifact.When == spec.WhenAlways || artifact.When == spec.WhenOnFailure,
		})
	}

	return json.Marshal(config)
}

type builder struct {
	opts options
	meta cicdclient.Spec
}

func (b *builder) cacheKey(name string) (string, error) {
	key := path.Join(b.meta.JobInfo.Name, b.meta.GitInfo.Ref)
	if name != "" {
		key = b.opts.variables.ExpandValue(name)
	}

	base := path.Join("projects", b.opts.cacheSharedKey, strconv.FormatInt(b.meta.JobInfo.ProjectID, 10))
	key = path.Join(base, key)
	if !strings.HasPrefix(key, base+"/") {
		return "", ErrCachePathTraversal
	}

	return key, nil
}
