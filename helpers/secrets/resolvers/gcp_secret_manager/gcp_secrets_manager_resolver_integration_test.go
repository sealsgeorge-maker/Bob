//go:build integration

package gcp_secret_manager

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

// Common test data
var (
	defaultEnv = map[string]string{
		"GCP_PROJECT_NUMBER":                           "1234567890",
		"GCP_WORKLOAD_IDENTITY_FEDERATION_POOL_ID":     "gitlab-pool",
		"GCP_WORKLOAD_IDENTITY_FEDERATION_PROVIDER_ID": "gitlab-provider",
		// Note: The ID token is provided via CI/CD job `id_tokens`, typically surfaced as $GCP_ID_TOKEN.
		// We don't assert it here at resolver level.
	}

	basicSecret = common.Secret{
		GCPSecretManager: &common.GCPSecretManagerSecret{},
	}
)

type testClientGCP struct {
	resp               string
	err                error
	gotSecret          *common.GCPSecretManagerSecret
	calls              int
	requireEnvDefaults bool // when true, assert GitLab default envs are present
}

func (c *testClientGCP) GetSecret(ctx context.Context, s *common.GCPSecretManagerSecret) (string, error) {
	c.calls++
	c.gotSecret = s

	if c.requireEnvDefaults {
		if os.Getenv("GCP_PROJECT_NUMBER") == "" ||
			os.Getenv("GCP_WORKLOAD_IDENTITY_FEDERATION_POOL_ID") == "" ||
			os.Getenv("GCP_WORKLOAD_IDENTITY_FEDERATION_PROVIDER_ID") == "" {
			return "", errors.New("expected GitLab GCP default env vars missing")
		}
	}
	return c.resp, c.err
}

func setEnvMap(t *testing.T, kv map[string]string) {
	for k, v := range kv {
		t.Setenv(k, v)
	}
}

func TestGCPSecretManagerResolver_Integration(t *testing.T) {
	secPtr := &common.GCPSecretManagerSecret{}

	tests := map[string]struct {
		secret        common.Secret
		setupEnv      func(t *testing.T)
		client        *testClientGCP
		expectedValue string
		expectError   bool
		errContains   string
		after         func(t *testing.T, tc *testClientGCP, sec common.Secret)
	}{
		"unsupported_when_nil": {
			secret:      common.Secret{}, // GCPSecretManager: nil
			client:      &testClientGCP{},
			expectError: true,
			errContains: "unsupported",
			after: func(t *testing.T, tc *testClientGCP, _ common.Secret) {
				assert.Equal(t, 0, tc.calls)
				assert.Nil(t, tc.gotSecret)
			},
		},
		"basic_success_and_pointer_forwarding": {
			secret:        common.Secret{GCPSecretManager: secPtr},
			client:        &testClientGCP{resp: "secret-value"},
			expectedValue: "secret-value",
			after: func(t *testing.T, tc *testClientGCP, _ common.Secret) {
				require.Equal(t, 1, tc.calls)
				require.NotNil(t, tc.gotSecret)
				assert.True(t, tc.gotSecret == secPtr, "must forward the same pointer")
			},
		},
		"propagates_service_error": {
			secret:      common.Secret{GCPSecretManager: &common.GCPSecretManagerSecret{}},
			client:      &testClientGCP{err: errors.New("Permission 'secretmanager.versions.access' denied")},
			expectError: true,
			errContains: "Permission",
			after: func(t *testing.T, tc *testClientGCP, _ common.Secret) {
				assert.Equal(t, 1, tc.calls)
				require.NotNil(t, tc.gotSecret)
			},
		},
		"empty_string_allowed": {
			secret:        common.Secret{GCPSecretManager: &common.GCPSecretManagerSecret{}},
			client:        &testClientGCP{resp: ""},
			expectedValue: "",
			after: func(t *testing.T, tc *testClientGCP, _ common.Secret) {
				assert.Equal(t, 1, tc.calls)
				require.NotNil(t, tc.gotSecret)
			},
		},
		"env_defaults_present_allows_access": {
			secret:        basicSecret, // empty server config; service expected to read defaults from env
			setupEnv:      func(t *testing.T) { setEnvMap(t, defaultEnv) },
			client:        &testClientGCP{resp: "ok-env", requireEnvDefaults: true},
			expectedValue: "ok-env",
			after: func(t *testing.T, tc *testClientGCP, _ common.Secret) {
				assert.Equal(t, 1, tc.calls)
				require.NotNil(t, tc.gotSecret)
			},
		},
		"env_defaults_missing_vars_yields_error": {
			secret: basicSecret,
			// intentionally do NOT set envs
			client:      &testClientGCP{requireEnvDefaults: true},
			expectError: true,
			errContains: "expected GitLab GCP default env vars missing",
			after: func(t *testing.T, tc *testClientGCP, _ common.Secret) {
				assert.Equal(t, 1, tc.calls)
				require.NotNil(t, tc.gotSecret)
			},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if tt.setupEnv != nil {
				tt.setupEnv(t)
			}

			r := &resolver{
				secret: tt.secret,
				client: tt.client,
			}

			if tt.secret.GCPSecretManager == nil {
				assert.False(t, r.IsSupported())
			} else {
				assert.True(t, r.IsSupported())
			}

			val, err := r.Resolve()

			if tt.expectError {
				require.Error(t, err)
				if tt.errContains != "" {
					assert.Contains(t, err.Error(), tt.errContains)
				}
				assert.Empty(t, val)
			} else {
				require.NoError(t, err)
				assert.Equal(t, tt.expectedValue, val)
			}

			if tt.after != nil {
				tt.after(t, tt.client, tt.secret)
			}
		})
	}
}
