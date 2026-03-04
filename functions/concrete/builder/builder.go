package builder

import (
	"encoding/json"
	"errors"
	"path"
	"strconv"
	"strings"
	"time"

	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	"gitlab.com/gitlab-org/gitlab-runner/functions/concrete/builder/variables"
	"gitlab.com/gitlab-org/gitlab-runner/functions/concrete/run"
	"gitlab.com/gitlab-org/gitlab-runner/functions/concrete/run/stages"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
	url_helpers "gitlab.com/gitlab-org/gitlab-runner/helpers/url"
)

var ErrCachePathTraversal = errors.New("cache path traversal")

func Build(job spec.Job, vars variables.Provider, options ...Option) ([]byte, error) {
	opts, err := newOptions(job, options)
	if err != nil {
		return nil, err
	}

	b := builder{opts: opts, meta: job, variables: vars}

	config := run.Config{
		CacheDir:           opts.cacheDir,
		ArchiverStagingDir: opts.archiverStagingDir,
		Shell:              opts.shell,
		Timeout:            time.Duration(b.meta.RunnerInfo.Timeout) * time.Second,
		ID:                 job.ID,
		Token:              job.Token,
		BaseURL:            vars.Get("CI_SERVER_URL"),
	}

	// TODO: implement prepare stage (clean leftover env files, masking DBs)
	//config.Prepare = stages.Prepare{
	//	CleanEnvFiles: true,
	//}

	config.GetSources, err = b.buildGetSources()
	if err != nil {
		return nil, err
	}

	config.CacheExtract, err = b.buildCacheExtract()
	if err != nil {
		return nil, err
	}

	config.ArtifactExtract = b.buildArtifactDownloads()
	config.Steps = b.buildSteps()
	config.ScriptTimeout = b.buildScriptTimeout()
	config.AfterScriptTimeout = b.buildAfterScriptTimeout()
	config.AfterScriptIgnoreErrors = variables.DefaultBool(
		b.variables, "AFTER_SCRIPT_IGNORE_ERRORS", true,
	)

	config.CacheArchive, err = b.buildCacheArchive()
	if err != nil {
		return nil, err
	}

	config.ArtifactsArchive = b.buildArtifactUploads()

	// TODO: implement cleanup stage (remove build dir based on git strategy)
	//config.Cleanup = stages.Cleanup{
	//	RemoveBuildDir: b.shouldRemoveBuildDir(),
	//	GitStrategy:    variables.Default(b.variables, "GIT_STRATEGY", "fetch"),
	//}

	return json.Marshal(config)
}

type builder struct {
	opts      options
	variables variables.Provider
	meta      spec.Job
}

func (b *builder) buildGetSources() (stages.GetSources, error) {
	gitAuthHelper := url_helpers.NewGitAuthHelper(url_helpers.GitAuthConfig{
		CloneURL:               b.opts.cloneURL,
		CredentialsURL:         b.variables.Get("CI_SERVER_URL"),
		RepoURL:                b.meta.GitInfo.RepoURL,
		GitSubmoduleForceHTTPS: variables.DefaultBool(b.variables, "GIT_SUBMODULE_FORCE_HTTPS", false),
		Token:                  b.meta.Token,
		ProjectPath:            b.variables.Get("CI_PROJECT_PATH"),
		Server: url_helpers.GitAuthServerConfig{
			Host:    b.variables.Get("CI_SERVER_HOST"),
			SSHHost: b.variables.Get("CI_SERVER_SHELL_SSH_HOST"),
			SSHPort: b.variables.Get("CI_SERVER_SHELL_SSH_PORT"),
		},
	}, !b.isFeatureFlagOn(featureflags.GitURLsWithoutTokens))

	remoteURL, err := gitAuthHelper.GetRemoteURL()
	if err != nil {
		return stages.GetSources{}, err
	}

	insteadOfs, err := gitAuthHelper.GetInsteadOfs()
	if err != nil {
		return stages.GetSources{}, err
	}

	return stages.GetSources{
		AllowGitFetch:     b.meta.AllowGitFetch,
		Checkout:          variables.DefaultBool(b.variables, "GIT_CHECKOUT", true),
		MaxAttempts:       variables.DefaultIntClamp(b.variables, "GET_SOURCES_ATTEMPTS", 1, 1, 10),
		SubmoduleStrategy: variables.Default(b.variables, "GIT_SUBMODULE_STRATEGY", "none"),
		LFSDisabled:       variables.DefaultBool(b.variables, "GIT_LFS_SKIP_SMUDGE", false),
		Depth:             b.meta.GitInfo.Depth,
		RepoURL:           b.meta.GitInfo.RepoURL,
		Refspecs:          b.meta.GitInfo.Refspecs,
		SHA:               b.meta.GitInfo.Sha,
		Ref:               b.meta.GitInfo.Ref,
		GitStrategy:       variables.Default(b.variables, "GIT_STRATEGY", "fetch"),
		GitCloneFlags:     b.splitVarFlags("GIT_CLONE_FLAGS"),
		GitFetchFlags:     b.splitVarFlags("GIT_FETCH_FLAGS"),
		GitCleanFlags:     b.splitVarFlags("GIT_CLEAN_FLAGS"),
		ObjectFormat:      variables.Default(b.variables, "GIT_OBJECT_FORMAT", "sha1"),

		SubmoduleDepth:       variables.DefaultIntClamp(b.variables, "GIT_SUBMODULE_DEPTH", 0, 0, 10000),
		SubmoduleUpdateFlags: b.splitVarFlags("GIT_SUBMODULE_UPDATE_FLAGS"),
		SubmodulePaths:       b.splitVarFlags("GIT_SUBMODULE_PATHS"),

		PreCloneStep: stages.Step{
			Step:              "pre_clone_script",
			Script:            b.opts.preCloneScript,
			OnSuccess:         true,
			BashExitCodeCheck: b.isFeatureFlagOn(featureflags.EnableBashExitCodeCheck),
			Debug:             b.opts.debug,
		},
		PostCloneStep: stages.Step{
			Step:              "post_clone_script",
			Script:            b.opts.postCloneScript,
			OnSuccess:         true,
			BashExitCodeCheck: b.isFeatureFlagOn(featureflags.EnableBashExitCodeCheck),
			Debug:             b.opts.debug,
		},

		ClearWorktreeOnRetry:  true,
		UseNativeClone:        b.isFeatureFlagOn(featureflags.UseGitNativeClone),
		UseBundleURIs:         b.isFeatureFlagOn(featureflags.UseGitBundleURIs),
		SafeDirectoryCheckout: b.opts.safeDirectoryCheckout,
		CleanGitConfig:        b.opts.gitCleanConfig,
		IsSharedEnv:           b.opts.isSharedEnv,
		UseCredentialHelper:   b.isFeatureFlagOn(featureflags.GitURLsWithoutTokens),
		RemoteHost:            url_helpers.OnlySchemeAndHost(remoteURL).String(),
		InsteadOfs:            insteadOfs,
	}, nil
}

func (b *builder) buildCacheExtract() ([]stages.CacheExtract, error) {
	var extracts []stages.CacheExtract

	for _, cache := range b.meta.Cache {
		if len(cache.Paths) == 0 && !cache.Untracked {
			continue
		}

		switch cache.Policy {
		case spec.CachePolicyUndefined, spec.CachePolicyPullPush, spec.CachePolicyPull:
		default:
			continue
		}

		sources, err := b.buildCacheSources(cache)
		if err != nil {
			return nil, err
		}
		if len(sources) == 0 {
			continue
		}

		extracts = append(extracts, stages.CacheExtract{
			Sources:              sources,
			Timeout:              variables.DefaultIntClamp(b.variables, "CACHE_REQUEST_TIMEOUT", 10, 1, 120),
			Concurrency:          variables.DefaultIntClamp(b.variables, "FASTZIP_EXTRACTOR_CONCURRENCY", 0, 0, 128),
			Paths:                cache.Paths,
			CleanupFailedExtract: b.isFeatureFlagOn(featureflags.CleanUpFailedCacheExtract),
			MaxAttempts:          variables.DefaultIntClamp(b.variables, "RESTORE_CACHE_ATTEMPTS", 1, 1, 10),
		})
	}

	return extracts, nil
}

func (b *builder) buildCacheSources(cache spec.Cache) ([]stages.CacheSource, error) {
	var sources []stages.CacheSource

	addSource := func(key string) error {
		resolved, err := b.cacheKey(key)
		if err != nil {
			return err
		}
		desc, err := b.opts.cacheDownloadDescriptor(key)
		if err != nil {
			return err
		}
		sources = append(sources, stages.CacheSource{
			Key:        resolved,
			Descriptor: desc,
		})
		return nil
	}

	if err := addSource(cache.Key); err != nil {
		return nil, err
	}

	for _, fk := range cache.FallbackKeys {
		_ = addSource(fk)
	}

	if fk := b.variables.Get("CACHE_FALLBACK_KEY"); fk != "" {
		if !strings.HasSuffix(fk, "-protected") {
			_ = addSource(fk)
		}
	}

	return sources, nil
}

func (b *builder) buildCacheArchive() ([]stages.CacheArchive, error) {
	var archives []stages.CacheArchive

	for _, cache := range b.meta.Cache {
		if len(cache.Paths) == 0 && !cache.Untracked {
			continue
		}

		key, err := b.cacheKey(cache.Key)
		if err != nil {
			continue
		}

		switch cache.Policy {
		case spec.CachePolicyUndefined, spec.CachePolicyPullPush, spec.CachePolicyPush:
		default:
			continue
		}

		archive := stages.CacheArchive{
			Key:              key,
			Untracked:        cache.Untracked,
			Paths:            cache.Paths,
			ArchiverFormat:   variables.Default(b.variables, "CACHE_COMPRESSION_FORMAT", b.opts.cacheArchiveFormat),
			CompressionLevel: variables.Default(b.variables, "CACHE_COMPRESSION_LEVEL", "default"),
			Timeout:          variables.DefaultIntClamp(b.variables, "CACHE_REQUEST_TIMEOUT", 10, 1, 120),
			OnSuccess:        cache.When == spec.CacheWhenAlways || cache.When == spec.CacheWhenOnSuccess,
			OnFailure:        cache.When == spec.CacheWhenAlways || cache.When == spec.CacheWhenOnFailure,
		}

		if b.opts.cacheUploadDescriptor != nil {
			archive.Descriptor, err = b.opts.cacheUploadDescriptor(cache.Key)
			if err != nil {
				return nil, err
			}
		}

		archives = append(archives, archive)
	}

	return archives, nil
}

func (b *builder) buildArtifactDownloads() []stages.ArtifactDownload {
	var downloads []stages.ArtifactDownload

	for _, dep := range b.meta.Dependencies {
		if len(dep.ArtifactsFile.Filename) == 0 {
			continue
		}

		downloads = append(downloads, stages.ArtifactDownload{
			ID:               dep.ID,
			Token:            dep.Token,
			ArtifactName:     dep.Name,
			Filename:         dep.ArtifactsFile.Filename,
			DownloadAttempts: variables.DefaultIntClamp(b.variables, "ARTIFACT_DOWNLOAD_ATTEMPTS", 1, 1, 10),
			Concurrency:      variables.DefaultIntClamp(b.variables, "FASTZIP_EXTRACTOR_CONCURRENCY", 0, 0, 128),
		})
	}

	return downloads
}

func (b *builder) buildSteps() []stages.Step {
	var steps []stages.Step
	var afterScript []stages.Step

	steps = append(steps, stages.Step{
		Step:              "pre_build_script",
		Script:            b.opts.preBuildScript,
		OnSuccess:         true,
		BashExitCodeCheck: b.isFeatureFlagOn(featureflags.EnableBashExitCodeCheck),
		Debug:             b.opts.debug,
	})

	for _, step := range b.meta.Steps {
		s := stages.Step{
			Step:              string(step.Name),
			Script:            step.Script,
			AllowFailure:      step.AllowFailure,
			OnSuccess:         step.When == spec.StepWhenAlways || step.When == spec.StepWhenOnSuccess,
			OnFailure:         step.When == spec.StepWhenAlways || step.When == spec.StepWhenOnFailure,
			BashExitCodeCheck: b.isFeatureFlagOn(featureflags.EnableBashExitCodeCheck),
			Debug:             b.opts.debug,
		}

		if step.Name == spec.StepNameAfterScript {
			s.AllowFailure = true
			s.OnSuccess = true
			s.OnFailure = true
			afterScript = append(afterScript, s)
			continue
		}

		steps = append(steps, s)
	}

	steps = append(steps, stages.Step{
		Step:      "post_build_script",
		Script:    b.opts.postBuildScript,
		OnSuccess: true,
		Debug:     b.opts.debug,
	})
	steps = append(steps, afterScript...)

	return steps
}

// buildScriptTimeout returns the script-phase timeout.
// Zero means "use the job-level timeout" (Config.Timeout).
func (b *builder) buildScriptTimeout() time.Duration {
	if v := b.variables.Get("RUNNER_SCRIPT_TIMEOUT"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return 0
}

func (b *builder) buildAfterScriptTimeout() time.Duration {
	if v := b.variables.Get("RUNNER_AFTER_SCRIPT_TIMEOUT"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return 5 * time.Minute
}

func (b *builder) buildArtifactUploads() []stages.ArtifactUpload {
	var uploads []stages.ArtifactUpload

	for _, artifact := range b.meta.Artifacts {
		if len(artifact.Paths) == 0 && !artifact.Untracked {
			continue
		}

		// GitLab provides an empty When, rather than provide the default
		if artifact.When == "" {
			artifact.When = spec.ArtifactWhenAlways
		}

		uploads = append(uploads, stages.ArtifactUpload{
			Untracked:        artifact.Untracked,
			Paths:            artifact.Paths,
			Exclude:          artifact.Exclude,
			ArtifactName:     artifact.Name,
			ExpireIn:         artifact.ExpireIn,
			Format:           string(artifact.Format),
			CompressionLevel: variables.Default(b.variables, "ARTIFACT_COMPRESSION_LEVEL", "default"),
			Type:             artifact.Type,
			OnSuccess:        artifact.When == spec.ArtifactWhenAlways || artifact.When == spec.ArtifactWhenOnSuccess,
			OnFailure:        artifact.When == spec.ArtifactWhenAlways || artifact.When == spec.ArtifactWhenOnFailure,

			// TODO: implement artifact metadata / SLSA provenance generation
			//GenerateMetadata: b.shouldGenerateArtifactMetadata(artifact),
			//MetadataConfig:   b.buildArtifactMetadataConfig(),
		})
	}

	return uploads
}

func (b *builder) cacheKey(name string) (string, error) {
	key := path.Join(b.meta.JobInfo.Name, b.meta.GitInfo.Ref)
	if name != "" {
		key = b.variables.ExpandValue(name)
	}

	// TODO: implement cache key hashing (FF_HASH_CACHE_KEYS)
	//if b.isFeatureFlagOn("FF_HASH_CACHE_KEYS") {
	//	key = fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
	//}

	base := path.Join("projects", b.opts.cacheSharedKey, strconv.FormatInt(b.meta.JobInfo.ProjectID, 10))
	key = path.Join(base, key)
	if !strings.HasPrefix(key, base+"/") {
		return "", ErrCachePathTraversal
	}

	return key, nil
}

func (b *builder) isFeatureFlagOn(flag string) bool {
	if b.opts.isFeatureFlagOn != nil {
		return b.opts.isFeatureFlagOn(flag)
	}
	return variables.DefaultBool(b.variables, flag, false)
}

// TODO: implement cleanup stage helper
//func (b *builder) shouldRemoveBuildDir() bool {
//	strategy := variables.Default(b.variables, "GIT_STRATEGY", "fetch")
//	return strategy == "clone" || strategy == "empty"
//}

// TODO: implement artifact metadata generation
//func (b *builder) shouldGenerateArtifactMetadata(artifact spec.Artifact) bool {
//	enabled := variables.DefaultBool(b.variables, "GENERATE_ARTIFACTS_METADATA", false)
//	return enabled && artifact.Format == spec.ArtifactFormatZip
//}

//func (b *builder) buildArtifactMetadataConfig() *stages.ArtifactMetadataConfig {
//	return &stages.ArtifactMetadataConfig{
//		RunnerID:      b.variables.Get("CI_RUNNER_ID"),
//		RepoURL:       strings.TrimSuffix(b.meta.GitInfo.RepoURL, ".git"),
//		RepoDigest:    b.meta.GitInfo.Sha,
//		JobName:       b.meta.JobInfo.Name,
//		ExecutorName:  "", // TODO: pass executor name through options
//		RunnerName:    "", // TODO: pass runner name through options
//		SchemaVersion: variables.Default(b.variables, "SLSA_PROVENANCE_SCHEMA_VERSION", "unknown"),
//	}
//}

func (b *builder) splitVarFlags(varName string) []string {
	v := b.variables.Get(varName)
	if v == "" {
		return nil
	}
	return strings.Fields(v)
}
