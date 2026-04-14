package oci

import (
	"context"
	"fmt"
	"strings"

	"github.com/docker/cli/cli/config"
	"github.com/docker/cli/cli/config/configfile"
	"github.com/docker/cli/cli/config/credentials"
	"github.com/docker/cli/cli/config/types"
	"github.com/google/go-containerregistry/pkg/authn"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"
)

const dockerEnvConfigVar = "DOCKER_AUTH_CONFIG"

type AuthLookupKeychain struct {
	lookup LookupValue
	ctx    context.Context
}

func NewAuthLookupKeychain(ctx context.Context, lookup LookupValue) *AuthLookupKeychain {
	return &AuthLookupKeychain{
		ctx:    ctx,
		lookup: lookup,
	}
}

func (ak *AuthLookupKeychain) Resolve(target authn.Resource) (authn.Authenticator, error) {
	authConfig, found := ak.lookup(dockerEnvConfigVar)

	if !found {
		log.Debug(ak.ctx, "auth environment variable not found, using anonymous authentication", "env_variable", dockerEnvConfigVar)
		return authn.Anonymous, nil
	}

	if authConfig == "" {
		log.Debug(ak.ctx, "auth environment variable is empty, using anonymous authentication", "env_variable", dockerEnvConfigVar)
		return authn.Anonymous, nil
	}

	configFile, err := config.LoadFromReader(strings.NewReader(authConfig))
	if err != nil {
		return nil, fmt.Errorf("resolving OCI registry authentication: %w", err)
	}

	authCfg, err := ak.authConfig(target, configFile)
	if err != nil {
		return nil, fmt.Errorf("resolving OCI registry authentication: %w", err)
	}

	if authCfg == nil {
		log.Debug(ak.ctx, "auth environment variable does not contain auth for target, using anonymous authentication", "env_variable", dockerEnvConfigVar, "target", target.RegistryStr())
		return authn.Anonymous, nil
	}

	log.Debug(ak.ctx, "auth config found, publishing image using credentials")
	return authn.FromConfig(*authCfg), nil
}

func (ak *AuthLookupKeychain) authConfig(target authn.Resource, configFile *configfile.ConfigFile) (*authn.AuthConfig, error) {
	var empty types.AuthConfig

	for _, key := range []string{target.String(), target.RegistryStr()} {
		cfg, err := getAuthConfig(configFile, key)
		if err != nil {
			return nil, fmt.Errorf("getting auth config for %s: %w", key, err)
		}

		if cfg != empty {
			return &authn.AuthConfig{
				Username:      cfg.Username,
				Password:      cfg.Password,
				Auth:          cfg.Auth,
				IdentityToken: cfg.IdentityToken,
				RegistryToken: cfg.RegistryToken,
			}, nil
		}
	}

	return nil, nil
}

// getAuthConfig returns a new credentials store from the settings in the configuration file
func getAuthConfig(configFile *configfile.ConfigFile, key string) (types.AuthConfig, error) {
	helper := configFile.CredentialsStore
	if h, ok := configFile.CredentialHelpers[key]; ok && key != "" {
		helper = h
	}
	if helper != "" {
		return credentials.NewNativeStore(configFile, helper).Get(key)
	}
	return credentials.NewFileStore(configFile).Get(key)
}
