package auth_test

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/functions/docker/auth"

	lauth "gitlab.com/gitlab-org/step-runner/dist/steps/docker/auth"
	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
)

// readOutputDockerConfig reads the output file written by auth.Run and unmarshals
// it into a DockerConfig for assertion.
func readOutputDockerConfig(t *testing.T, path string) auth.DockerConfig {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)

	var out struct {
		Name  string          `json:"name"`
		Value json.RawMessage `json:"value"`
	}
	require.NoError(t, json.Unmarshal(data, &out))
	require.Equal(t, "auth", out.Name)

	var cfg auth.DockerConfig
	require.NoError(t, json.Unmarshal(out.Value, &cfg))
	return cfg
}

func TestRun(t *testing.T) {
	tests := map[string]struct {
		inputs    func(t *testing.T) map[string]*structpb.Value
		wantErr   string
		assertCfg func(t *testing.T, cfg auth.DockerConfig)
	}{
		"username auth writes base64 auth entry": {
			inputs: func(*testing.T) map[string]*structpb.Value {
				return map[string]*structpb.Value{
					"registry": structpb.NewStringValue("registry.example.com"),
					"username": structpb.NewStringValue("user"),
					"password": structpb.NewStringValue("pass"),
				}
			},
			assertCfg: func(t *testing.T, cfg auth.DockerConfig) {
				require.Contains(t, cfg.Auths, "registry.example.com")
				want := base64.StdEncoding.EncodeToString([]byte("user:pass"))
				assert.Equal(t, want, cfg.Auths["registry.example.com"].Auth)
			},
		},
		"credential helper sets credHelpers entry": {
			inputs: func(*testing.T) map[string]*structpb.Value {
				return map[string]*structpb.Value{
					"registry":    structpb.NewStringValue("123456.dkr.ecr.us-east-1.amazonaws.com"),
					"helper_name": structpb.NewStringValue("ecr-login"),
				}
			},
			assertCfg: func(t *testing.T, cfg auth.DockerConfig) {
				require.Contains(t, cfg.CredHelpers, "123456.dkr.ecr.us-east-1.amazonaws.com")
				assert.Equal(t, "ecr-login", cfg.CredHelpers["123456.dkr.ecr.us-east-1.amazonaws.com"])
			},
		},
		"store name sets credsStore": {
			inputs: func(*testing.T) map[string]*structpb.Value {
				return map[string]*structpb.Value{
					"store_name": structpb.NewStringValue("osxkeychain"),
				}
			},
			assertCfg: func(t *testing.T, cfg auth.DockerConfig) {
				assert.Equal(t, "osxkeychain", cfg.CredsStore)
			},
		},
		"no auth method returns error": {
			inputs: func(*testing.T) map[string]*structpb.Value {
				return map[string]*structpb.Value{}
			},
			wantErr: "provide one of username, helper name, or store name",
		},
		"multiple auth methods returns error": {
			inputs: func(*testing.T) map[string]*structpb.Value {
				return map[string]*structpb.Value{
					"registry":    structpb.NewStringValue("registry.example.com"),
					"username":    structpb.NewStringValue("user"),
					"password":    structpb.NewStringValue("pass"),
					"helper_name": structpb.NewStringValue("ecr-login"),
				}
			},
			wantErr: "only one of username, helper name, or store name can be set",
		},
		"helper_name without registry returns error": {
			inputs: func(*testing.T) map[string]*structpb.Value {
				return map[string]*structpb.Value{
					"helper_name": structpb.NewStringValue("ecr-login"),
				}
			},
			wantErr: "registry is required when helper name is set",
		},
		"config_file input is used as existing config path": {
			inputs: func(t *testing.T) map[string]*structpb.Value {
				seed := auth.DockerConfig{
					Auths:       map[string]auth.AuthEntry{"existing.io": {Auth: "existing"}},
					CredHelpers: make(map[string]string),
				}
				data, err := json.Marshal(seed)
				require.NoError(t, err)
				cfgPath := filepath.Join(t.TempDir(), "config.json")
				require.NoError(t, os.WriteFile(cfgPath, data, 0o600))

				return map[string]*structpb.Value{
					"registry":    structpb.NewStringValue("new.io"),
					"username":    structpb.NewStringValue("user"),
					"password":    structpb.NewStringValue("pass"),
					"config_file": structpb.NewStringValue(cfgPath),
				}
			},
			assertCfg: func(t *testing.T, cfg auth.DockerConfig) {
				assert.Contains(t, cfg.Auths, "existing.io", "existing entry should be preserved")
				assert.Contains(t, cfg.Auths, "new.io", "new entry should be added")
			},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			stepsCtx := bldr.StepsContext(t).
				WithInputs(tt.inputs(t)).
				Build()

			err := lauth.Run(t.Context(), stepsCtx)

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}

			require.NoError(t, err)

			if tt.assertCfg != nil {
				cfg := readOutputDockerConfig(t, stepsCtx.GetOutputFile())
				tt.assertCfg(t, cfg)
			}
		})
	}
}
