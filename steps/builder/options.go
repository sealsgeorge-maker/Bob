package builder

import (
	"gitlab.com/gitlab-org/gitlab-runner/steps/builder/variables"
)

type buildOptions struct {
	workingDir string
	tlsCAFile  string
	shell      string
	variables  variables.Provider
}

type Option func(*buildOptions) error

func newOptions(options []Option) (buildOptions, error) {
	opts := buildOptions{}

	for _, configure := range options {
		err := configure(&opts)
		if err != nil {
			return opts, err
		}
	}

	return opts, nil
}

func WithWorkingDir(dir string) Option {
	return func(o *buildOptions) error {
		o.workingDir = dir
		return nil
	}
}

func WithTLSCAFile(tlsCAFile string) Option {
	return func(o *buildOptions) error {
		o.tlsCAFile = tlsCAFile
		return nil
	}
}

func WithShell(shell string) Option {
	return func(o *buildOptions) error {
		o.shell = shell
		return nil
	}
}

func WithVariableProvider(provider variables.Provider) Option {
	return func(o *buildOptions) error {
		o.variables = provider
		return nil
	}
}
