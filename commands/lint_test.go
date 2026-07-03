//go:build !integration

package commands_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/commands"
)

func TestNewLintCommandDoesNotMutateEnv(t *testing.T) {
	t.Setenv("CONFIG_FILE", "")
	require.NoError(t, os.Unsetenv("CONFIG_FILE"))

	_ = commands.NewLintCommand()

	_, set := os.LookupEnv("CONFIG_FILE")
	assert.False(t, set, "command construction must not set CONFIG_FILE")
}

func TestLintConfigFile(t *testing.T) {
	tests := []struct {
		name        string
		fixtureFile string
		wantErr     bool
		errContains string
	}{
		{
			name:        "valid config",
			fixtureFile: "testdata/lint/valid.toml",
			wantErr:     false,
		},
		{
			name:        "misspelled top-level key",
			fixtureFile: "testdata/lint/misspelled_key.toml",
			wantErr:     true,
			errContains: "buids_dir",
		},
		{
			name:        "wrong section header",
			fixtureFile: "testdata/lint/wrong_section.toml",
			wantErr:     true,
			errContains: "runner",
		},
		{
			name:        "invalid TOML syntax",
			fixtureFile: "testdata/lint/invalid_syntax.toml",
			wantErr:     true,
			errContains: "invalid TOML syntax",
		},
		{
			name:        "file not found",
			fixtureFile: "testdata/lint/nonexistent.toml",
			wantErr:     true,
			errContains: "config file not found",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(tc.fixtureFile)
			err := commands.LintConfigFile(path)
			if tc.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.errContains)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
