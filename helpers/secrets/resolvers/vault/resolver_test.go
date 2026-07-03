//go:build !integration

package vault

import (
	"errors"
	"fmt"
	"testing"

	"github.com/openbao/openbao/api/v2"
	"github.com/stretchr/testify/assert"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/secrets"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/vault/service"
)

func TestResolver_Name(t *testing.T) {
	r := newResolver(spec.Secret{})
	assert.Equal(t, resolverName, r.Name())
}

func TestResolver_IsSupported(t *testing.T) {
	tests := map[string]struct {
		secret        spec.Secret
		expectedVault bool
	}{
		"supported secret": {
			secret: spec.Secret{
				Vault: &spec.VaultSecret{},
			},
			expectedVault: true,
		},
		"unsupported secret": {
			secret:        spec.Secret{},
			expectedVault: false,
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			r := newResolver(tt.secret)
			assert.Equal(t, tt.expectedVault, r.IsSupported())
		})
	}
}

func TestResolver_Resolve(t *testing.T) {
	secret := spec.Secret{
		Vault: &spec.VaultSecret{
			Server: spec.VaultServer{
				URL:       "test_url",
				Namespace: "test_namespace",
			},
		},
	}

	tests := map[string]struct {
		secret                    spec.Secret
		vaultServiceCreationError error
		assertVaultServiceMock    func(s *service.MockVault)
		expectedValue             string
		expectedError             error
	}{
		"error on support detection": {
			expectedError: new(secrets.ResolvingUnsupportedSecretError),
		},
		"error on vault service creation": {
			secret:                    secret,
			vaultServiceCreationError: assert.AnError,
			expectedError:             assert.AnError,
		},
		"error on field resolving": {
			secret: secret,
			assertVaultServiceMock: func(s *service.MockVault) {
				s.On("GetField", secret.Vault, secret.Vault).
					Return(nil, assert.AnError).
					Once()
			},
			expectedError: assert.AnError,
		},
		"field resolved properly": {
			secret: secret,
			assertVaultServiceMock: func(s *service.MockVault) {
				s.On("GetField", secret.Vault, secret.Vault).
					Return(struct{ Date string }{Date: "2020-08-24"}, nil).
					Once()
			},
			expectedValue: "{2020-08-24}",
			expectedError: nil,
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			serviceMock := service.NewMockVault(t)

			if tt.assertVaultServiceMock != nil {
				tt.assertVaultServiceMock(serviceMock)
			}

			oldNewVaultService := newVaultService
			defer func() {
				newVaultService = oldNewVaultService
			}()
			newVaultService = func(url string, namespace string, auth service.Auth) (service.Vault, error) {
				assert.Equal(t, tt.secret.Vault.Server.URL, url)
				assert.Equal(t, tt.secret.Vault, auth)
				assert.Equal(t, tt.secret.Vault.Server.Namespace, namespace)
				return serviceMock, tt.vaultServiceCreationError
			}

			r := newResolver(tt.secret)

			value, err := r.Resolve()

			if tt.expectedError != nil {
				assert.ErrorAs(t, err, &tt.expectedError)
				return
			}

			assert.NoError(t, err)
			assert.Equal(t, tt.expectedValue, value)
		})
	}
}

// TestResolver_Resolve_VaultErrorClassification verifies that the resolver maps
// Vault errors to the correct job failure reason:
//   - user-fault statuses (401/403/404) -> ConfigurationError (-> ScriptFailure)
//   - Vault server faults (5xx)          -> RunnerExternalDependencyFailure
//   - everything else (incl. 400)        -> unclassified (-> RunnerSystemFailure)
//
// See https://gitlab.com/gitlab-com/gl-infra/production-engineering/-/work_items/28729
func TestResolver_Resolve_VaultErrorClassification(t *testing.T) {
	tests := map[string]struct {
		statusCode int
		// expectedReason is the FailureReason of the resulting *common.BuildError,
		// or "" if the error should NOT be wrapped in a BuildError.
		expectedReason spec.JobFailureReason
	}{
		"400 bad request is unclassified":  {400, ""},
		"401 unauthorized is config error": {401, common.ConfigurationError},
		"403 forbidden is config error":    {403, common.ConfigurationError},
		"404 not found is config error":    {404, common.ConfigurationError},
		"500 server error is external dep": {500, common.RunnerExternalDependencyFailure},
		"503 sealed vault is external dep": {503, common.RunnerExternalDependencyFailure},
	}

	secret := spec.Secret{
		Vault: &spec.VaultSecret{
			Server: spec.VaultServer{URL: "test_url"},
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			vaultErr := fmt.Errorf("authenticating Vault client: %w",
				&api.ResponseError{StatusCode: tt.statusCode, Errors: []string{"err"}})

			oldNewVaultService := newVaultService
			defer func() { newVaultService = oldNewVaultService }()
			newVaultService = func(_, _ string, _ service.Auth) (service.Vault, error) {
				return nil, vaultErr
			}

			r := newResolver(secret)
			_, err := r.Resolve()
			assert.Error(t, err)

			var buildErr *common.BuildError
			isBuildErr := errors.As(err, &buildErr)
			if tt.expectedReason != "" {
				assert.True(t, isBuildErr, "expected *common.BuildError, got %T: %v", err, err)
				assert.Equal(t, tt.expectedReason, buildErr.FailureReason)
			} else {
				assert.False(t, isBuildErr, "unclassified status must not be tagged as BuildError")
			}
		})
	}
}
