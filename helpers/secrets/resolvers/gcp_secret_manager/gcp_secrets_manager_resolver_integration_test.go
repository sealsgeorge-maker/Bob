//go:build integration

package gcp_secret_manager

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

// testClientGCP is a minimal test double (won’t clash with mocks.go).
// It records calls and returns configured response/error.
type testClientGCP struct {
	resp      string
	err       error
	gotSecret *common.GCPSecretManagerSecret
	calls     int
}

func (c *testClientGCP) GetSecret(ctx context.Context, s *common.GCPSecretManagerSecret) (string, error) {
	c.calls++
	c.gotSecret = s
	return c.resp, c.err
}

func TestGCPSecretManagerResolver_Integration(t *testing.T) {
	// Reusable pointer to check pass-through without assuming fields.
	secPtr := &common.GCPSecretManagerSecret{}

	tests := map[string]struct {
		secret        common.Secret
		client        *testClientGCP
		expectedValue string
		expectError   bool
		errContains   string
		after         func(t *testing.T, tc *testClientGCP, sec common.Secret)
	}{
		"unsupported_when_nil": {
			secret:      common.Secret{ /* GCPSecretManager: nil */ },
			client:      &testClientGCP{},
			expectError: true,
			errContains: "unsupported",
			after: func(t *testing.T, tc *testClientGCP, _ common.Secret) {
				assert.Equal(t, 0, tc.calls, "client must not be called when unsupported")
				assert.Nil(t, tc.gotSecret)
			},
		},
		"basic_success_and_pointer_forwarding": {
			secret: common.Secret{
				GCPSecretManager: secPtr,
			},
			client:        &testClientGCP{resp: "secret-value"},
			expectedValue: "secret-value",
			after: func(t *testing.T, tc *testClientGCP, _ common.Secret) {
				require.Equal(t, 1, tc.calls)
				require.NotNil(t, tc.gotSecret)
				// exact pointer pass-through
				assert.True(t, tc.gotSecret == secPtr, "resolver should forward the same *common.GCPSecretManagerSecret pointer")
			},
		},
		"propagates_service_error": {
			secret: common.Secret{
				GCPSecretManager: &common.GCPSecretManagerSecret{},
			},
			client:      &testClientGCP{err: errors.New("Permission 'secretmanager.versions.access' denied")},
			expectError: true,
			errContains: "Permission",
			after: func(t *testing.T, tc *testClientGCP, _ common.Secret) {
				assert.Equal(t, 1, tc.calls)
				require.NotNil(t, tc.gotSecret)
			},
		},
		"empty_string_allowed": {
			secret: common.Secret{
				GCPSecretManager: &common.GCPSecretManagerSecret{},
			},
			client:        &testClientGCP{resp: ""},
			expectedValue: "",
			after: func(t *testing.T, tc *testClientGCP, _ common.Secret) {
				assert.Equal(t, 1, tc.calls)
				require.NotNil(t, tc.gotSecret)
			},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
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
