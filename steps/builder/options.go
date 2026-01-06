package builder

import (
	"gitlab.com/fiveturns/cicdclient"

	"gitlab.com/gitlab-org/gitlab-runner/steps/builder/variables"
	"gitlab.com/gitlab-org/gitlab-runner/steps/cacheprovider"
)

type options struct {
	workingDir                string
	cacheDir                  string
	archiverStagingDir        string
	shell                     string
	cacheArchiveFormat        string
	cacheSharedKey            string
	cacheMaxUploadArchiveSize int64
	variables                 variables.Provider
	cacheUploadDescriptor     func(string) (cacheprovider.Descriptor, error)
	cacheDownloadDescriptor   func(string) (cacheprovider.Descriptor, error)
}

type Option func(*options) error

func newOptions(meta cicdclient.Spec, opts []Option) (options, error) {
	var options options

	options.workingDir = "work"
	options.cacheDir = "cache"

	options.cacheArchiveFormat = "zip"
	options.shell = "sh"

	for _, o := range opts {
		err := o(&options)
		if err != nil {
			return options, err
		}
	}

	if options.variables == nil {
		// todo: usual variable provider is from spec
		// but for now we have this set from Runner
		// options.variables =
	}

	return options, nil
}

func WithWorkingDir(dir string) Option {
	return func(o *options) error {
		o.workingDir = dir
		return nil
	}
}

func WithCacheDir(dir string) Option {
	return func(o *options) error {
		o.cacheDir = dir
		return nil
	}
}

func WitharchiverStagingDir(dir string) Option {
	return func(o *options) error {
		o.archiverStagingDir = dir
		return nil
	}
}

func WithVariableProvider(provider variables.Provider) Option {
	return func(o *options) error {
		o.variables = provider
		return nil
	}
}

func WithShell(shell string) Option {
	return func(o *options) error {
		o.shell = shell
		return nil
	}
}

func WithCacheSharedKey(key string) Option {
	return func(o *options) error {
		o.cacheSharedKey = key
		return nil
	}
}

func WithCacheMaxArchiveSize(size int64) Option {
	return func(o *options) error {
		o.cacheMaxUploadArchiveSize = size
		return nil
	}
}

func WithCacheUploadDescriptor(fn func(string) (cacheprovider.Descriptor, error)) Option {
	return func(o *options) error {
		o.cacheUploadDescriptor = fn
		return nil
	}
}

func WithCacheDownloadDescriptor(fn func(string) (cacheprovider.Descriptor, error)) Option {
	return func(o *options) error {
		o.cacheDownloadDescriptor = fn
		return nil
	}
}
