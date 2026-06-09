package auth

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// validParams returns a Params that passes validation, for use as a baseline in
// tests that want to tweak one field at a time.
func validParams(t *testing.T, authMethod string) Params {
	t.Helper()
	p := Params{OutputFile: filepath.Join(t.TempDir(), "out.json")}
	switch authMethod {
	case "username":
		p.Registry = "registry.example.com"
		p.Username = "user"
		p.Password = "pass"
	case "helper":
		p.Registry = "registry.example.com"
		p.HelperName = "ecr-login"
	case "store":
		p.StoreName = "osxkeychain"
	default:
		t.Fatalf("unknown auth method %q", authMethod)
	}
	return p
}

func TestValidate(t *testing.T) {
	tests := map[string]struct {
		mutate  func(*Params)
		wantErr string
	}{
		"valid username params": {
			mutate: func(p *Params) {},
		},
		"valid helper params": {
			mutate: func(p *Params) {
				p.Username = ""
				p.Password = ""
				p.HelperName = "ecr-login"
			},
		},
		"valid store params": {
			mutate: func(p *Params) {
				p.Username = ""
				p.Password = ""
				p.Registry = ""
				p.StoreName = "osxkeychain"
			},
		},
		"no output files": {
			mutate:  func(p *Params) { p.OutputFile = ""; p.ExportFile = "" },
			wantErr: "at least one of output file or export file is required",
		},
		"export file only is valid": {
			mutate: func(p *Params) { p.OutputFile = ""; p.ExportFile = filepath.Join(t.TempDir(), "exp.json") },
		},
		"no auth method": {
			mutate:  func(p *Params) { p.Username = ""; p.Password = "" },
			wantErr: "provide one of username, helper name, or store name",
		},
		"multiple auth methods": {
			mutate:  func(p *Params) { p.HelperName = "ecr-login" },
			wantErr: "only one of username, helper name, or store name can be set",
		},
		"username without registry": {
			mutate:  func(p *Params) { p.Registry = "" },
			wantErr: "registry is required when username is set",
		},
		"username without password": {
			mutate:  func(p *Params) { p.Password = "" },
			wantErr: "password is required when username is set",
		},
		"helper without registry": {
			mutate: func(p *Params) {
				p.Username = ""
				p.Password = ""
				p.Registry = ""
				p.HelperName = "ecr-login"
			},
			wantErr: "registry is required when helper name is set",
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			p := validParams(t, "username")
			tt.mutate(&p)
			err := p.validate()
			if tt.wantErr != "" {
				require.EqualError(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func readOutputFile(t *testing.T, path string) OutputFile {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var out OutputFile
	require.NoError(t, json.Unmarshal(data, &out))
	return out
}

func extractDockerConfig(t *testing.T, out OutputFile) DockerConfig {
	t.Helper()
	var cfg DockerConfig
	if out.Name == "DOCKER_AUTH_CONFIG" {
		var jsonStr string
		require.NoError(t, json.Unmarshal(out.Value, &jsonStr))
		require.NoError(t, json.Unmarshal([]byte(jsonStr), &cfg))
	} else {
		require.NoError(t, json.Unmarshal(out.Value, &cfg))
	}
	return cfg
}

func TestRun(t *testing.T) {
	tests := map[string]struct {
		params     func(outFile, expFile string) Params
		seedConfig *DockerConfig
		wantErr    string
		assertFunc func(t *testing.T, cfg DockerConfig)
	}{
		"username writes base64 auth entry": {
			params: func(outFile, _ string) Params {
				return Params{
					Registry:   "registry.example.com",
					Username:   "myuser",
					Password:   "mypassword",
					OutputFile: outFile,
				}
			},
			assertFunc: func(t *testing.T, cfg DockerConfig) {
				require.Contains(t, cfg.Auths, "registry.example.com")
				want := base64.StdEncoding.EncodeToString([]byte("myuser:mypassword"))
				assert.Equal(t, want, cfg.Auths["registry.example.com"].Auth)
			},
		},
		"username merges with existing config": {
			params: func(outFile, _ string) Params {
				return Params{
					Registry:   "ghcr.io",
					Username:   "newuser",
					Password:   "newpassword",
					OutputFile: outFile,
				}
			},
			seedConfig: &DockerConfig{
				Auths:       map[string]AuthEntry{"registry.example.com": {Auth: "existing"}},
				CredHelpers: make(map[string]string),
			},
			assertFunc: func(t *testing.T, cfg DockerConfig) {
				assert.Contains(t, cfg.Auths, "registry.example.com", "existing entry should be preserved")
				require.Contains(t, cfg.Auths, "ghcr.io")
				want := base64.StdEncoding.EncodeToString([]byte("newuser:newpassword"))
				assert.Equal(t, want, cfg.Auths["ghcr.io"].Auth)
			},
		},
		"helper sets cred helper for registry": {
			params: func(outFile, _ string) Params {
				return Params{
					Registry:   "123456.dkr.ecr.us-east-1.amazonaws.com",
					HelperName: "ecr-login",
					OutputFile: outFile,
				}
			},
			assertFunc: func(t *testing.T, cfg DockerConfig) {
				require.Contains(t, cfg.CredHelpers, "123456.dkr.ecr.us-east-1.amazonaws.com")
				assert.Equal(t, "ecr-login", cfg.CredHelpers["123456.dkr.ecr.us-east-1.amazonaws.com"])
			},
		},
		"store sets default creds store": {
			params: func(outFile, _ string) Params {
				return Params{StoreName: "osxkeychain", OutputFile: outFile}
			},
			assertFunc: func(t *testing.T, cfg DockerConfig) {
				assert.Equal(t, "osxkeychain", cfg.CredsStore)
			},
		},
		"output file value is a JSON object": {
			params: func(outFile, _ string) Params {
				return Params{
					Registry:   "registry.example.com",
					Username:   "u",
					Password:   "p",
					OutputFile: outFile,
				}
			},
			assertFunc: func(t *testing.T, cfg DockerConfig) {
				// extractDockerConfig already proved the value is a raw JSON object,
				// so receiving a valid cfg here is sufficient.
				assert.NotNil(t, cfg.Auths)
			},
		},
		"export file value is a JSON string": {
			params: func(_, expFile string) Params {
				return Params{
					Registry:   "registry.example.com",
					Username:   "u",
					Password:   "p",
					ExportFile: expFile,
				}
			},
			assertFunc: func(t *testing.T, cfg DockerConfig) {
				assert.NotNil(t, cfg.Auths)
			},
		},
		"writes to both output and export files": {
			params: func(outFile, expFile string) Params {
				return Params{
					Registry:   "registry.example.com",
					Username:   "u",
					Password:   "p",
					OutputFile: outFile,
					ExportFile: expFile,
				}
			},
			assertFunc: func(t *testing.T, cfg DockerConfig) {
				assert.Contains(t, cfg.Auths, "registry.example.com")
			},
		},
		"creates output directory if missing": {
			params: func(outFile, _ string) Params {
				// nest the path several directories deep
				return Params{
					Registry:   "registry.example.com",
					Username:   "u",
					Password:   "p",
					OutputFile: filepath.Join(filepath.Dir(outFile), "a", "b", "c", "out.json"),
				}
			},
			assertFunc: func(t *testing.T, cfg DockerConfig) {
				assert.NotNil(t, cfg.Auths)
			},
		},
		"validation error is returned": {
			params: func(outFile, _ string) Params {
				return Params{OutputFile: outFile} // no auth method
			},
			wantErr: "provide one of username, helper name, or store name",
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			tmpDir := t.TempDir()
			outFile := filepath.Join(tmpDir, "out.json")
			expFile := filepath.Join(tmpDir, "exp.json")

			p := tt.params(outFile, expFile)

			if tt.seedConfig != nil {
				data, err := json.Marshal(tt.seedConfig)
				require.NoError(t, err)
				cfgPath := filepath.Join(tmpDir, "config.json")
				require.NoError(t, os.WriteFile(cfgPath, data, 0o600))
				p.ConfigPath = cfgPath
			}

			err := Run(p)

			if tt.wantErr != "" {
				require.EqualError(t, err, tt.wantErr)
				return
			}

			require.NoError(t, err)

			if p.OutputFile != "" {
				out := readOutputFile(t, p.OutputFile)
				assert.Equal(t, "auth", out.Name)
				// value must be a raw JSON object, not a string
				assert.NotEqual(t, byte('"'), out.Value[0], "output file value should be a JSON object")
				if tt.assertFunc != nil {
					tt.assertFunc(t, extractDockerConfig(t, out))
				}
			}

			if p.ExportFile != "" {
				out := readOutputFile(t, p.ExportFile)
				assert.Equal(t, "DOCKER_AUTH_CONFIG", out.Name)
				// value must be a JSON-encoded string
				assert.Equal(t, byte('"'), out.Value[0], "export file value should be a JSON string")
				if tt.assertFunc != nil {
					tt.assertFunc(t, extractDockerConfig(t, out))
				}
			}

			if p.OutputFile != "" && p.ExportFile != "" {
				outCfg := extractDockerConfig(t, readOutputFile(t, p.OutputFile))
				expCfg := extractDockerConfig(t, readOutputFile(t, p.ExportFile))
				assert.Equal(t, outCfg, expCfg, "both files should contain the same docker config")
			}
		})
	}
}

func TestReadConfig(t *testing.T) {
	t.Run("returns empty config when file does not exist", func(t *testing.T) {
		cfg, err := readConfig("/nonexistent/path/config.json")
		require.NoError(t, err)
		assert.NotNil(t, cfg.Auths)
		assert.NotNil(t, cfg.CredHelpers)
	})

	t.Run("returns error for invalid JSON", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.json")
		require.NoError(t, os.WriteFile(path, []byte("not valid json"), 0o600))

		_, err := readConfig(path)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "parsing config")
	})

	t.Run("returns error when file cannot be read", func(t *testing.T) {
		if os.Getuid() == 0 {
			t.Skip("Cannot test permission errors when running as root")
		}
		path := filepath.Join(t.TempDir(), "config.json")
		require.NoError(t, os.WriteFile(path, []byte("{}"), 0o600))
		require.NoError(t, os.Chmod(path, 0o000))
		t.Cleanup(func() { _ = os.Chmod(path, 0o600) })

		_, err := readConfig(path)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "reading config")
	})
}
