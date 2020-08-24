package secret_engines

import (
	"fmt"

	"gitlab.com/gitlab-org/gitlab-runner/helpers/vault"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/vault/internal/registry"
)

type Factory func(client vault.Client, path string) vault.SecretEngine

var reg = registry.New("secret engine")

func MustRegisterFactory(engineName string, factory Factory) {
	err := reg.Register(engineName, factory)
	if err != nil {
		panic(fmt.Sprintf("registering factory: %v", err))
	}
}

func GetFactory(engineName string) (Factory, error) {
	factory, err := reg.Get(engineName)
	if err != nil {
		return nil, err
	}

	return factory.(Factory), nil
}
