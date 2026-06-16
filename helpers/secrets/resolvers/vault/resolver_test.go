//go:build !integration

package vault

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/secrets"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/vault"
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

// TestResolver_Resolve_VaultErrorClassification verifies that user-induced
// Vault auth/authz errors are reported as ConfigurationError (which maps to
// ScriptFailure), while genuine server-side failures stay unclassified and
// bubble up as RunnerSystemFailure. See
// https://gitlab.com/gitlab-com/gl-infra/production-engineering/-/work_items/28729
func TestResolver_Resolve_VaultErrorClassification(t *testing.T) {
	tests := map[string]struct {
		statusCode               int
		expectConfigurationError bool
	}{
		"400 bad request is user error":  {400, true},
		"401 unauthorized is user error": {401, true},
		"403 forbidden is user error":    {403, true},
		"404 not found stays system":     {404, false},
		"500 server error stays system":  {500, false},
		"503 sealed vault stays system":  {503, false},
	}

	secret := spec.Secret{
		Vault: &spec.VaultSecret{
			Server: spec.VaultServer{URL: "test_url"},
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			vaultErr := fmt.Errorf("authenticating Vault client: %w",
				vault.NewAPIResponseErrorForTest(tt.statusCode, []string{"err"}))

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
			if tt.expectConfigurationError {
				assert.True(t, isBuildErr, "expected *common.BuildError, got %T: %v", err, err)
				assert.Equal(t, common.ConfigurationError, buildErr.FailureReason)
			} else {
				assert.False(t, isBuildErr, "5xx/4xx-non-auth errors must not be tagged as BuildError")
			}
		})
	}
}
