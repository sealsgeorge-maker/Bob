package di

import (
	"fmt"
	"os"
	"path/filepath"

	"gitlab.com/gitlab-org/step-runner/dist/steps/docker/auth"
	"gitlab.com/gitlab-org/step-runner/dist/steps/script"
	"gitlab.com/gitlab-org/step-runner/dist/steps/step/oci/build"
	"gitlab.com/gitlab-org/step-runner/dist/steps/step/oci/promote"
	"gitlab.com/gitlab-org/step-runner/pkg/api/service"
	"gitlab.com/gitlab-org/step-runner/pkg/cache/git"
	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/function"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"
	"gitlab.com/gitlab-org/step-runner/proto"
)

/*
Container provides Dependency Injection (DI) for the step-runner.

DI is where an object's dependencies are passed to it, rather than being created internally.
Promotes loose coupling, testability, and maintainability.
Ideally, constructors are called only in two places: DI, and test builders. This makes it easy to change
the constructor function signature.

For example, creating dependencies within an object:

- OCIFetcher depends on `internal.NewClient` and `cache.New`
- Changing `internal.NewClient` or `cache.New` function signatures forces a change in OCIFetcher

	func NewOCIFetcher() *OCIFetcher {
		return &OCIFetcher{
			client: internal.NewClient(cache.New()),
		}
	}

Creating dependencies using DI:

- OCIFetcher only depends on internal.Client (even better, an interface of Client)
- Changing NewClient or cache.New requires no change in OCIFetcher
- Requires DI Container.OCIFetcher()

	func NewOCIFetcher(client *internal.Client) *OCIFetcher {
		return &OCIFetcher{ client: client }
	}
*/
type Container struct {
	stepFuncs  map[string]stepFuncDefn
	gitFetcher *git.GitFetcher // Singleton GitFetcher instance
}

type stepFuncDefn = struct {
	spec     *proto.Spec
	function runner.StepFunc
}

func NewContainer(opts ...func(*Container)) *Container {
	c := &Container{
		stepFuncs: make(map[string]stepFuncDefn),
	}

	// default step functions
	WithStepFunc("docker/auth", auth.Spec(), auth.Run)(c)
	WithStepFunc("script", script.Spec(), script.Run)(c)
	WithStepFunc("function/oci/build", build.Spec(), build.Run)(c)
	WithStepFunc("step/oci/build", build.Spec(), build.Run)(c)
	WithStepFunc("function/oci/publish", promote.Spec(), promote.Run)(c)
	WithStepFunc("step/oci/promote", promote.Spec(), promote.Run)(c)

	for _, opt := range opts {
		opt(c)
	}

	return c
}

func WithStepFunc(name string, spec *proto.Spec, function runner.StepFunc) func(*Container) {
	return func(c *Container) {
		c.stepFuncs[name] = stepFuncDefn{spec: spec, function: function}
	}
}

func (c *Container) ResourceParser() (*resource.Parser, error) {
	gitFetcher, err := c.GitFetcher()
	if err != nil {
		return nil, fmt.Errorf("creating function resource parser: %w", err)
	}

	stepFuncFinder, err := c.StepFuncFinder()
	if err != nil {
		return nil, fmt.Errorf("creating function resource parser: %w", err)
	}

	return resource.NewParser(gitFetcher, stepFuncFinder, c.OCIClient()), nil
}

func (c *Container) OCIClient() *oci.Client {
	remoteStore := c.RemoteImageStore()
	cachedStore := c.CachedImageStore(remoteStore)
	return oci.NewClient(cachedStore, remoteStore)
}

func (c *Container) RemoteImageStore() *oci.RemoteImageStore {
	return oci.NewRemoteImageStore(filepath.Join(os.TempDir(), "step-runner-image-store"))
}

func (c *Container) CachedImageStore(store oci.ImageStore) *oci.CachedImageStore {
	return oci.NewCachedImageStore(store, filepath.Join(os.TempDir(), "step-runner-caches-store"))
}

func (c *Container) StepParser() (*function.Parser, error) {
	stepResParser, err := c.ResourceParser()
	if err != nil {
		return nil, fmt.Errorf("creating function parser: %w", err)
	}

	stepFuncFinder, err := c.StepFuncFinder()
	if err != nil {
		return nil, fmt.Errorf("creating function parser: %w", err)
	}

	return function.NewParser(stepResParser, stepFuncFinder), nil
}

func (c *Container) CacheDir() (string, error) {
	cacheDir := filepath.Join(os.TempDir(), "step-runner-cache")
	if err := os.MkdirAll(cacheDir, 0o750); err != nil {
		return "", fmt.Errorf("creating cache dir %q: %w", cacheDir, err)
	}

	return cacheDir, nil
}

func (c *Container) GitFetcher() (*git.GitFetcher, error) {
	// Return existing instance if already created (singleton pattern)
	if c.gitFetcher != nil {
		return c.gitFetcher, nil
	}

	cacheDir, err := c.CacheDir()
	if err != nil {
		return nil, fmt.Errorf("creating git fetcher: %w", err)
	}

	// Create new instance and store for future use
	c.gitFetcher = git.New(cacheDir, git.CloneOptions{Depth: 1})
	return c.gitFetcher, nil
}

func (c *Container) StepRunnerService() (*service.StepRunnerService, error) {
	env, err := runner.NewEnvironmentFromOS()
	if err != nil {
		return nil, fmt.Errorf("creating step-runner service: %w", err)
	}

	stepParser, err := c.StepParser()
	if err != nil {
		return nil, fmt.Errorf("creating step-runner service: %w", err)
	}

	return service.New(stepParser, env), nil
}

func (c *Container) StepFuncFinder() (runner.StepFuncFinder, error) {
	repository := runner.NewStepFunctionRepository()

	for name, specDef := range c.stepFuncs {
		err := repository.Register(name, specDef.spec, specDef.function)
		if err != nil {
			return nil, err
		}
	}

	return repository.Find, nil
}
