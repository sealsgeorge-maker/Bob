package main

import (
	"encoding/base64"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/functions/docker/auth"
)

func makeGetenv(env map[string]string) func(string) string {
	return func(key string) string {
		return env[key]
	}
}

func writeTestConfig(t *testing.T, path string, cfg auth.DockerConfig) {
	t.Helper()
	data, err := json.Marshal(cfg)
	require.NoError(t, err, "marshalling test config")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700), "creating test config dir")
	require.NoError(t, os.WriteFile(path, data, 0o600), "writing test config")
}

func readOutput(t *testing.T, path string) auth.OutputFile {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err, "reading output file")
	var out auth.OutputFile
	require.NoError(t, json.Unmarshal(data, &out), "parsing output file")
	return out
}

func extractDockerConfig(t *testing.T, out auth.OutputFile) auth.DockerConfig {
	t.Helper()
	var cfg auth.DockerConfig

	// Handle both raw JSON and JSON string formats
	if out.Name == "DOCKER_AUTH_CONFIG" {
		// For export-file, the value is a JSON-encoded string
		var jsonStr string
		require.NoError(t, json.Unmarshal(out.Value, &jsonStr), "parsing JSON string from export value")
		require.NoError(t, json.Unmarshal([]byte(jsonStr), &cfg), "parsing docker config from JSON string")
	} else {
		// For output-file, the value is raw JSON
		require.NoError(t, json.Unmarshal(out.Value, &cfg), "parsing docker config from output value")
	}

	return cfg
}

func TestRun(t *testing.T) {
	tests := []struct {
		name       string
		registry   string
		username   string
		helperName string
		storeName  string
		config     string
		outputFile string // "USE_DEFAULT" to auto-generate, empty to pass ""
		exportFile string // "USE_DEFAULT" to auto-generate, empty to pass ""
		env        map[string]string
		seedConfig *auth.DockerConfig
		wantErr    string
		assertFunc func(t *testing.T, cfg auth.DockerConfig)
	}{
		{
			name:       "auth adds base64 entry",
			registry:   "registry.gitlab.com",
			username:   "myuser",
			helperName: "",
			storeName:  "",
			config:     "",
			outputFile: "USE_DEFAULT",
			exportFile: "",
			env: map[string]string{
				"DOCKER_PASSWORD": "mypassword",
			},
			assertFunc: func(t *testing.T, cfg auth.DockerConfig) {
				require.Contains(t, cfg.Auths, "registry.gitlab.com")
				want := base64.StdEncoding.EncodeToString([]byte("myuser:mypassword"))
				assert.Equal(t, want, cfg.Auths["registry.gitlab.com"].Auth)
			},
		},
		{
			name:       "auth merges with existing config",
			registry:   "ghcr.io",
			username:   "newuser",
			helperName: "",
			storeName:  "",
			config:     "",
			outputFile: "USE_DEFAULT",
			exportFile: "",
			env: map[string]string{
				"DOCKER_PASSWORD": "newpassword",
			},
			seedConfig: &auth.DockerConfig{
				Auths: map[string]auth.AuthEntry{
					"registry.gitlab.com": {Auth: base64.StdEncoding.EncodeToString([]byte("existing:creds"))},
				},
				CredHelpers: make(map[string]string),
			},
			assertFunc: func(t *testing.T, cfg auth.DockerConfig) {
				assert.Contains(t, cfg.Auths, "registry.gitlab.com", "existing entry should be preserved")
				require.Contains(t, cfg.Auths, "ghcr.io")
				want := base64.StdEncoding.EncodeToString([]byte("newuser:newpassword"))
				assert.Equal(t, want, cfg.Auths["ghcr.io"].Auth)
			},
		},
		{
			name:       "auth missing password env var",
			registry:   "registry.gitlab.com",
			username:   "myuser",
			helperName: "",
			storeName:  "",
			config:     "",
			outputFile: "USE_DEFAULT",
			exportFile: "",
			env:        map[string]string{},
			wantErr:    "password is required when username is set",
		},
		{
			name:       "auth missing registry",
			registry:   "",
			username:   "myuser",
			helperName: "",
			storeName:  "",
			config:     "",
			outputFile: "USE_DEFAULT",
			exportFile: "",
			env: map[string]string{
				"DOCKER_PASSWORD": "mypassword",
			},
			wantErr: "registry is required when username is set",
		},
		{
			name:       "helper sets cred helper for registry",
			registry:   "123456.dkr.ecr.us-east-1.amazonaws.com",
			username:   "",
			helperName: "ecr-login",
			storeName:  "",
			config:     "",
			outputFile: "USE_DEFAULT",
			exportFile: "",
			env:        map[string]string{},
			assertFunc: func(t *testing.T, cfg auth.DockerConfig) {
				require.Contains(t, cfg.CredHelpers, "123456.dkr.ecr.us-east-1.amazonaws.com")
				assert.Equal(t, "ecr-login", cfg.CredHelpers["123456.dkr.ecr.us-east-1.amazonaws.com"])
			},
		},
		{
			name:       "helper missing registry",
			registry:   "",
			username:   "",
			helperName: "ecr-login",
			storeName:  "",
			config:     "",
			outputFile: "USE_DEFAULT",
			exportFile: "",
			env:        map[string]string{},
			wantErr:    "registry is required when helper name is set",
		},
		{
			name:       "store sets default creds store",
			registry:   "",
			username:   "",
			helperName: "",
			storeName:  "osxkeychain",
			config:     "",
			outputFile: "USE_DEFAULT",
			exportFile: "",
			env:        map[string]string{},
			assertFunc: func(t *testing.T, cfg auth.DockerConfig) {
				assert.Equal(t, "osxkeychain", cfg.CredsStore)
			},
		},
		{
			name:       "no auth type provided",
			registry:   "",
			username:   "",
			helperName: "",
			storeName:  "",
			config:     "",
			outputFile: "USE_DEFAULT",
			exportFile: "",
			env:        map[string]string{},
			wantErr:    "provide one of username, helper name, or store name",
		},
		{
			name:       "multiple auth types provided",
			registry:   "registry.gitlab.com",
			username:   "myuser",
			helperName: "ecr-login",
			storeName:  "",
			config:     "",
			outputFile: "USE_DEFAULT",
			exportFile: "",
			env: map[string]string{
				"DOCKER_PASSWORD": "mypassword",
			},
			wantErr: "only one of username, helper name, or store name can be set",
		},
		{
			name:       "explicit config path",
			registry:   "registry.gitlab.com",
			username:   "myuser",
			helperName: "",
			storeName:  "",
			config:     "USE_EXPLICIT",
			outputFile: "USE_DEFAULT",
			exportFile: "",
			env: map[string]string{
				"DOCKER_PASSWORD": "mypassword",
			},
			seedConfig: &auth.DockerConfig{
				Auths:       map[string]auth.AuthEntry{"existing.io": {Auth: "abc123"}},
				CredHelpers: make(map[string]string),
			},
			assertFunc: func(t *testing.T, cfg auth.DockerConfig) {
				assert.Contains(t, cfg.Auths, "existing.io", "existing entry from explicit config should be preserved")
				assert.Contains(t, cfg.Auths, "registry.gitlab.com")
			},
		},
		{
			name:       "writes to both output-file and export-file",
			registry:   "registry.gitlab.com",
			username:   "myuser",
			helperName: "",
			storeName:  "",
			config:     "",
			outputFile: "USE_DEFAULT",
			exportFile: "USE_DEFAULT",
			env: map[string]string{
				"DOCKER_PASSWORD": "mypassword",
			},
			assertFunc: func(t *testing.T, cfg auth.DockerConfig) {
				require.Contains(t, cfg.Auths, "registry.gitlab.com")
				want := base64.StdEncoding.EncodeToString([]byte("myuser:mypassword"))
				assert.Equal(t, want, cfg.Auths["registry.gitlab.com"].Auth)
			},
		},
		{
			name:       "writes to only export-file when output-file is empty",
			registry:   "registry.gitlab.com",
			username:   "myuser",
			helperName: "",
			storeName:  "",
			config:     "",
			outputFile: "",
			exportFile: "USE_DEFAULT",
			env: map[string]string{
				"DOCKER_PASSWORD": "mypassword",
			},
			assertFunc: func(t *testing.T, cfg auth.DockerConfig) {
				require.Contains(t, cfg.Auths, "registry.gitlab.com")
			},
		},
		{
			name:       "both output-file and export-file empty",
			registry:   "registry.gitlab.com",
			username:   "myuser",
			helperName: "",
			storeName:  "",
			config:     "",
			outputFile: "",
			exportFile: "",
			env: map[string]string{
				"DOCKER_PASSWORD": "mypassword",
			},
			wantErr: "at least one of output file or export file is required",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := t.TempDir()

			env := make(map[string]string)
			maps.Copy(env, tt.env)
			env["HOME"] = tmpDir

			configArg := tt.config
			switch configArg {
			case "":
				if tt.seedConfig != nil {
					writeTestConfig(t, filepath.Join(tmpDir, ".docker", "config.json"), *tt.seedConfig)
				}
			case "USE_EXPLICIT":
				configArg = filepath.Join(tmpDir, "custom", "config.json")
				if tt.seedConfig != nil {
					writeTestConfig(t, configArg, *tt.seedConfig)
				}
			}

			outputPath := tt.outputFile
			if outputPath == "USE_DEFAULT" {
				outputPath = filepath.Join(tmpDir, "output.json")
			}

			exportPath := tt.exportFile
			if exportPath == "USE_DEFAULT" {
				exportPath = filepath.Join(tmpDir, "export.json")
			}

			args := []string{
				"--registry", tt.registry,
				"--username", tt.username,
				"--helper-name", tt.helperName,
				"--store-name", tt.storeName,
				"--config", configArg,
				"--output-file", outputPath,
				"--export-file", exportPath,
			}

			err := run(args, makeGetenv(env))

			if tt.wantErr != "" {
				require.Error(t, err)
				assert.EqualError(t, err, tt.wantErr)
				return
			}

			require.NoError(t, err)

			// Verify output-file if specified
			if outputPath != "" {
				out := readOutput(t, outputPath)
				assert.Equal(t, "auth", out.Name, "output-file should have name 'auth'")

				cfg := extractDockerConfig(t, out)
				if tt.assertFunc != nil {
					tt.assertFunc(t, cfg)
				}
			}

			// Verify export-file if specified
			if exportPath != "" {
				out := readOutput(t, exportPath)
				assert.Equal(t, "DOCKER_AUTH_CONFIG", out.Name, "export-file should have name 'DOCKER_AUTH_CONFIG'")

				cfg := extractDockerConfig(t, out)
				if tt.assertFunc != nil {
					tt.assertFunc(t, cfg)
				}
			}

			// When both are written, verify they contain the same Docker config data
			if outputPath != "" && exportPath != "" {
				outputFile := readOutput(t, outputPath)
				exportFile := readOutput(t, exportPath)

				outputCfg := extractDockerConfig(t, outputFile)
				exportCfg := extractDockerConfig(t, exportFile)

				assert.Equal(t, outputCfg, exportCfg, "both files should contain the same Docker config data")
			}
		})
	}
}

func TestParseLogLevel(t *testing.T) {
	tests := map[string]struct {
		input string
		want  logLevel
	}{
		"debug":              {input: "debug", want: levelDebug},
		"DEBUG uppercase":    {input: "DEBUG", want: levelDebug},
		"debug with spaces":  {input: "  debug  ", want: levelDebug},
		"empty string":       {input: "", want: levelInfo},
		"info":               {input: "info", want: levelInfo},
		"unrecognised value": {input: "verbose", want: levelInfo},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tt.want, parseLogLevel(tt.input))
		})
	}
}

func TestRunOutputDirCreation(t *testing.T) {
	tmpDir := t.TempDir()
	// Nest the output file several directories deep — none of them exist yet.
	outputPath := filepath.Join(tmpDir, "a", "b", "c", "output.json")

	args := []string{
		"--registry", "registry.gitlab.com",
		"--username", "testuser",
		"--helper-name", "",
		"--store-name", "",
		"--config", "",
		"--output-file", outputPath,
		"--export-file", "",
	}

	env := map[string]string{
		"HOME":            tmpDir,
		"DOCKER_PASSWORD": "testpass",
	}

	require.NoError(t, run(args, makeGetenv(env)))
	assert.FileExists(t, outputPath)
}

func TestOutputValueIsJSON(t *testing.T) {
	tmpDir := t.TempDir()
	outputPath := filepath.Join(tmpDir, "output.json")

	args := []string{
		"--registry", "registry.gitlab.com",
		"--username", "testuser",
		"--helper-name", "",
		"--store-name", "",
		"--config", "",
		"--output-file", outputPath,
		"--export-file", "",
	}

	env := map[string]string{
		"HOME":            tmpDir,
		"DOCKER_PASSWORD": "testpass",
	}

	require.NoError(t, run(args, makeGetenv(env)))

	data, err := os.ReadFile(outputPath)
	require.NoError(t, err)

	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(data, &raw))

	valueBytes, ok := raw["value"]
	require.True(t, ok, "output should contain a value field")
	assert.NotEqual(t, byte('"'), valueBytes[0], "value should be a JSON object, not a string")

	var cfg auth.DockerConfig
	assert.NoError(t, json.Unmarshal(valueBytes, &cfg), "value should be valid DockerConfig JSON")
}

func TestExportValueIsJSONString(t *testing.T) {
	tmpDir := t.TempDir()
	exportPath := filepath.Join(tmpDir, "export.json")

	args := []string{
		"--registry", "registry.gitlab.com",
		"--username", "testuser",
		"--helper-name", "",
		"--store-name", "",
		"--config", "",
		"--output-file", "",
		"--export-file", exportPath,
	}

	env := map[string]string{
		"HOME":            tmpDir,
		"DOCKER_PASSWORD": "testpass",
	}

	require.NoError(t, run(args, makeGetenv(env)))

	data, err := os.ReadFile(exportPath)
	require.NoError(t, err)

	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(data, &raw))

	valueBytes, ok := raw["value"]
	require.True(t, ok, "export should contain a value field")
	assert.Equal(t, byte('"'), valueBytes[0], "export value should be a JSON string")

	// Parse the JSON string to get the actual Docker config
	var jsonStr string
	require.NoError(t, json.Unmarshal(valueBytes, &jsonStr))

	var cfg auth.DockerConfig
	assert.NoError(t, json.Unmarshal([]byte(jsonStr), &cfg), "JSON string should contain valid DockerConfig")
}
