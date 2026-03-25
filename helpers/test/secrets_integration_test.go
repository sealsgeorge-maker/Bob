//go:build linux && integration

package test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	_ "gitlab.com/gitlab-org/gitlab-runner/helpers/secrets/resolvers/gitlab_secrets_manager"
	_ "gitlab.com/gitlab-org/gitlab-runner/helpers/secrets/resolvers/vault"

	"github.com/go-jose/go-jose/v4"
	sqjwt "github.com/go-jose/go-jose/v4/jwt"
	log "github.com/hashicorp/go-hclog"
	"github.com/openbao/openbao/api/v2"
	"github.com/openbao/openbao/sdk/v2/helper/logging"
	"github.com/openbao/openbao/sdk/v2/helper/testcluster"
	"github.com/openbao/openbao/sdk/v2/helper/testcluster/docker"
	"github.com/stretchr/testify/require"
)

const (
	jwtAuthMountPath        = "pipeline-jwt"
	jwtAuthRole             = "pipeline-role"
	secretMount             = "pipeline-secrets"
	secretName              = "MY_SECRET"
	secretValue             = "SUPER_SECRET_1"
	inaccessibleSecretName  = "OTHER_SECRET"
	inaccessibleSecretValue = "SUPER_SECRET_2"
)

func setupTestInstance(t *testing.T, client *api.Client) string {
	// Create JWT signer, generate JWT
	key, err := ecdsa.GenerateKey(elliptic.P521(), rand.Reader)
	require.NoError(t, err)

	sig, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES512, Key: key}, (&jose.SignerOptions{}).WithType("JWT"))
	require.NoError(t, err)

	rawJwt, err := sqjwt.Signed(sig).Claims(sqjwt.Claims{
		Subject:   "project_path:gitlab-org/gitlab-runner:ref_type:branch:ref:main",
		Issuer:    "https://gitlab.com",
		Audience:  sqjwt.Audience{"https://openbao.org"},
		NotBefore: sqjwt.NewNumericDate(time.Now().Add(-5 * time.Second)),
	}).Claims(map[string]any{
		"project_path": "gitlab-org/gitlab-runner",
		"ref_type":     "branch",
		"ref":          "main",
	}).Serialize()
	require.NoError(t, err)
	require.NotEmpty(t, rawJwt)

	pubBytes, err := x509.MarshalPKIXPublicKey(key.Public())
	require.NoError(t, err)

	publicKey := pem.EncodeToMemory(&pem.Block{
		Type:  "PUBLIC KEY",
		Bytes: pubBytes,
	})

	// Mount and configure JWT auth method.
	err = client.Sys().EnableAuth(jwtAuthMountPath, "jwt", "enabling-auth")
	require.NoError(t, err)

	_, err = client.Logical().Write(fmt.Sprintf("auth/%v/config", jwtAuthMountPath), map[string]any{
		"jwt_validation_pubkeys": string(publicKey),
		"bound_issuer":           "https://gitlab.com",
	})
	require.NoError(t, err)

	_, err = client.Logical().Write(fmt.Sprintf("auth/%v/role/%v", jwtAuthMountPath, jwtAuthRole), map[string]any{
		"role_type":       "jwt",
		"bound_audiences": []string{"https://openbao.org"},
		"bound_subject":   "project_path:gitlab-org/gitlab-runner:ref_type:branch:ref:main",
		"token_policies":  []string{"gitlab-org/gitlab-runner"},
		"user_claim":      "sub",
	})
	require.NoError(t, err)

	err = client.Sys().PutPolicy("gitlab-org/gitlab-runner", `
path "pipeline-secrets/data/MY_SECRET" {
	capabilities = ["read"]
}
`)
	require.NoError(t, err)

	// Set up secret mount and write secrets.
	err = client.Sys().Mount(secretMount, &api.MountInput{
		Type: "kv-v2",
	})
	require.NoError(t, err)

	_, err = client.Logical().Write(fmt.Sprintf("%v/data/%v", secretMount, secretName), map[string]any{
		"data": map[string]any{
			"value": secretValue,
		},
	})
	require.NoError(t, err)

	_, err = client.Logical().Write(fmt.Sprintf("%v/data/%v", secretMount, inaccessibleSecretName), map[string]any{
		"data": map[string]any{
			"value": inaccessibleSecretValue,
		},
	})
	require.NoError(t, err)

	// Validate we can authenticate and read the secret; this ensures setup
	// above is sufficient.
	authResp, err := client.Logical().Write(fmt.Sprintf("auth/%v/login", jwtAuthMountPath), map[string]any{
		"role": jwtAuthRole,
		"jwt":  rawJwt,
	})
	require.NoError(t, err)
	require.NotNil(t, authResp)
	require.NotNil(t, authResp.Auth)

	authedClient, err := client.Clone()
	require.NoError(t, err)

	authedClient.SetToken(authResp.Auth.ClientToken)

	secretResp, err := client.Logical().Read(fmt.Sprintf("%v/data/%v", secretMount, secretName))
	require.NoError(t, err)
	require.NotNil(t, secretResp)
	require.NotNil(t, secretResp.Data)
	require.Contains(t, secretResp.Data, "data")
	require.Contains(t, secretResp.Data["data"].(map[string]any), "value")
	storedSecretValue := secretResp.Data["data"].(map[string]any)["value"].(string)
	require.Equal(t, secretValue, storedSecretValue)

	authedClient.Auth().Token().RevokeSelf(authResp.Auth.ClientToken)

	return rawJwt
}

func TestSecrets_VaultIntegration(t *testing.T) {
	secretsTestCases := []struct {
		name string
		repo string
		args []string
	}{
		{
			name: "open bao",
			repo: "quay.io/openbao/openbao",
		},
		{
			name: "hashicorp vault",
			repo: "public.ecr.aws/hashicorp/vault",

			// We use docker.NewTestDockerCluster for convenience of running a single
			// node. By specifying the in-memory storage backend, we get a config that
			// works across Vault and OpenBao but which is not HA-enabled. This is
			// faster to start up and perform integration tests with but lacks the
			// ability to connect to additional nodes.
			//
			// Using the OpenBao SDK gets us an OSI-licensed cluster infrastructure,
			// but requires us to adjust the CLI arguments manually to account for some
			// OpenBao-specific environment variables.
			args: []string{"-log-format=json", "-config=/openbao/config"},
		},
	}

	for _, tc := range secretsTestCases {
		t.Run(tc.name, func(t *testing.T) {
			testSecretsIntegrationVault(t, tc.repo, tc.args...)
		})
	}
}

type inmemTestStorage struct{}

func (i *inmemTestStorage) Start(context.Context, *testcluster.ClusterOptions) error { return nil }
func (i *inmemTestStorage) Cleanup() error                                           { return nil }
func (i *inmemTestStorage) Opts() map[string]any                                     { return map[string]any{} }
func (i *inmemTestStorage) Type() string                                             { return "inmem" }

var _ testcluster.ClusterStorage = &inmemTestStorage{}

func testSecretsIntegrationVault(t *testing.T, repo string, args ...string) {
	if testing.Short() {
		t.Skip("Skipping long tests: this fetches OpenBao container images and executes them")
	}

	opts := &docker.DockerClusterOptions{
		ImageRepo: repo,
		ImageTag:  "latest",
		Args:      args,
		Storage:   &inmemTestStorage{},

		ClusterOptions: testcluster.ClusterOptions{
			ClusterName: strings.ReplaceAll(t.Name(), "/", "-"),
			Logger:      logging.NewVaultLogger(log.Trace).Named(t.Name()),

			NumCores: 1,
			VaultNodeConfig: &testcluster.VaultNodeConfig{
				LogLevel: "TRACE",
				AdditionalListeners: []any{
					map[string]any{
						"tcp": map[string]any{
							"address":     "0.0.0.0:8300",
							"tls_disable": true,
						},
					},
				},
			},
		},
	}

	// We set a very short timeout here: this context is only used for
	// leadership checks, which will always fail if the cluster is not
	// HA-enabled. This lets us skip out early without waiting for the
	// cluster to elect a leader.
	//
	// This is a workaround until https://github.com/openbao/openbao/pull/1738
	// is merged and is updated in our go.mod.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cluster, err := docker.NewDockerCluster(ctx, opts)
	require.NoError(t, err)
	defer cluster.Cleanup()

	client := cluster.ClusterNodes[0].APIClient()
	require.NotNil(t, client)

	jwt := setupTestInstance(t, client)
	require.NotEmpty(t, jwt)

	// Cluster above uses a custom certificate.
	os.Setenv("VAULT_CACERT", cluster.GetCACertPEMFile())

	// Fetch the secret
	assertSecretFetch(t, client.Address(), jwt, secretName, secretValue, false)

	// Validate we can't fetch an unauthorized secret
	assertSecretFetch(t, client.Address(), jwt, inaccessibleSecretName, inaccessibleSecretValue, true)
}

func assertSecretFetch(t *testing.T, url string, jwt string, name string, value string, expectFailure bool) {
	registry := common.GetSecretResolverRegistry()
	resolver, err := registry.GetFor(spec.Secret{
		Vault: &spec.VaultSecret{
			Server: spec.VaultServer{
				URL: url,
				Auth: spec.VaultAuth{
					Name: "jwt",
					Path: jwtAuthMountPath,
					Data: spec.VaultAuthData{
						"jwt":  jwt,
						"role": jwtAuthRole,
					},
				},
			},
			Engine: spec.VaultEngine{
				Name: "kv-v2",
				Path: secretMount,
			},
			Path:  name,
			Field: "value",
		},
	})
	require.NoError(t, err)
	require.NotNil(t, resolver)

	require.True(t, resolver.IsSupported())
	secret, err := resolver.Resolve()

	if !expectFailure {
		require.NoError(t, err)
		require.Equal(t, value, secret)
	} else {
		require.Error(t, err)
		require.NotEqual(t, value, secret)
	}
}
