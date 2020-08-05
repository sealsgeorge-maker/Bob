package common

import (
	"errors"
	"fmt"

	"gitlab.com/gitlab-org/gitlab-runner/helpers"
)

type logger interface {
	Println(args ...interface{})
	Warningln(args ...interface{})
}

type SecretsResolver interface {
	Resolve(secrets Secrets) (JobVariables, error)
}

type SecretResolverRegistry interface {
	Register(f secretResolverFactory)
}

type secretResolverFactory func(secret Secret) SecretResolver

type SecretResolver interface {
	Name() string
	IsSupported() bool
	Resolve(variableKey string) (*JobVariable, error)
}

var (
	secretsResolver = new(defaultResolver)

	ErrMissingLogger = errors.New("logger not provided")
)

var getSecretsResolver = func(l logger) (SecretsResolver, error) {
	if l == nil {
		return nil, ErrMissingLogger
	}

	secretsResolverCopy := *secretsResolver
	secretsResolverCopy.logger = l

	return &secretsResolverCopy, nil
}

func RegisterSecretResolverFactory(f secretResolverFactory) {
	secretsResolver.Register(f)
}

type defaultResolver struct {
	logger                  logger
	secretResolverFactories []secretResolverFactory
}

func (r *defaultResolver) Resolve(secrets Secrets) (JobVariables, error) {
	if secrets == nil {
		return nil, nil
	}

	msg := fmt.Sprintf(
		"%sResolving secrets%s",
		helpers.ANSI_BOLD_CYAN,
		helpers.ANSI_RESET,
	)
	r.logger.Println(msg)

	variables := make(JobVariables, 0)
	for variableKey, secret := range secrets {
		r.logger.Println(fmt.Sprintf("Resolving secret %q...", variableKey))

		v, err := r.handleSecret(variableKey, secret)
		if err != nil {
			return nil, err
		}

		if v != nil {
			variables = append(variables, *v)
		}
	}

	return variables, nil
}

func (r *defaultResolver) handleSecret(variableKey string, secret Secret) (*JobVariable, error) {
	for _, f := range r.secretResolverFactories {
		sr := f(secret)
		if !sr.IsSupported() {
			continue
		}

		r.logger.Println(fmt.Sprintf("Using %q secret resolver...", sr.Name()))

		return sr.Resolve(variableKey)
	}

	r.logger.Warningln("No resolver found for the secret; not resolved")

	return nil, nil
}

func (r *defaultResolver) Register(f secretResolverFactory) {
	r.secretResolverFactories = append(r.secretResolverFactories, f)
}
