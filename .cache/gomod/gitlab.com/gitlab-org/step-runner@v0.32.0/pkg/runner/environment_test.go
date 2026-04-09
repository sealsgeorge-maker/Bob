package runner

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNewEnvironment(t *testing.T) {
	t.Run("loads all operating system environment variables", func(t *testing.T) {
		require.NoError(t, os.Setenv("LANG", "en"))
		defer func() { _ = os.Unsetenv("LANG") }()

		env, err := NewEnvironmentFromOS()
		require.NoError(t, err)
		require.Equal(t, "en", env.Values()["LANG"])
	})

	t.Run("loads predefined operating system environment variables", func(t *testing.T) {
		require.NoError(t, os.Setenv("LANG", "en"))
		require.NoError(t, os.Setenv("FOO", "BAR"))
		defer func() { _ = os.Unsetenv("LANG") }()
		defer func() { _ = os.Unsetenv("FOO") }()

		env, err := NewEnvironmentFromOSWithKnownVars()
		require.NoError(t, err)
		require.Equal(t, "en", env.Values()["LANG"])
		require.NotContains(t, env.Values(), "FOO")
	})

	t.Run("excludes environment variables based on a predicate", func(t *testing.T) {
		require.NoError(t, os.Setenv("INCLUDE_VALUE", "1"))
		require.NoError(t, os.Setenv("EXCLUDE_VALUE", "2"))
		defer func() { _ = os.Unsetenv("INCLUDE_VALUE") }()
		defer func() { _ = os.Unsetenv("EXCLUDE_VALUE") }()

		env, err := NewEnvironmentFromOS(func(envName string) bool { return strings.HasPrefix(envName, "EXCLUDE_") })
		require.NoError(t, err)
		require.Equal(t, "1", env.Values()["INCLUDE_VALUE"])
		require.NotContains(t, env.Values(), "EXCLUDE_VALUE")
	})
}

func TestEnvironment_AddLexicalScope(t *testing.T) {
	t.Run("adds to a new environment", func(t *testing.T) {
		a := NewKVEnvironment("foo", "bar")
		b := a.AddLexicalScope(map[string]string{"baz": "qux"})

		require.Equal(t, map[string]string{"foo": "bar"}, a.Values())
		require.Equal(t, map[string]string{"foo": "bar", "baz": "qux"}, b.Values())
	})

	t.Run("added lexical scope takes precedence over already added environment", func(t *testing.T) {
		a := NewKVEnvironment("foo", "bar")
		b := a.AddLexicalScope(map[string]string{"foo": "qux"})

		require.Equal(t, map[string]string{"foo": "qux"}, b.Values())
	})

	t.Run("does not add scope if there are no vars", func(t *testing.T) {
		a := NewKVEnvironment("foo", "bar")
		b := a.AddLexicalScope(map[string]string{})

		require.Same(t, a, b)
	})
}

func TestEnvironment_Mutations(t *testing.T) {
	t.Run("mutations have higher precedence than initial values", func(t *testing.T) {
		env := NewKVEnvironment("foo", "bar")
		env.Mutate(NewKVEnvironment("foo", "baz", "ping", "pop"))
		env.Mutate(NewKVEnvironment("foo", "bap"))

		require.Equal(t, map[string]string{"foo": "bap", "ping": "pop"}, env.Values())
	})

	t.Run("child environments accesses mutated values", func(t *testing.T) {
		grandparent := NewKVEnvironment("a", "a_value")
		parent := grandparent.AddLexicalScope(map[string]string{"b": "b_value"})
		child := parent.AddLexicalScope(map[string]string{"c": "c_value"})

		require.Equal(t, map[string]string{"a": "a_value"}, grandparent.Values())
		require.Equal(t, map[string]string{"a": "a_value", "b": "b_value"}, parent.Values())
		require.Equal(t, map[string]string{"a": "a_value", "b": "b_value", "c": "c_value"}, child.Values())

		parent.Mutate(NewKVEnvironment("b", "new_b_value"))

		require.Equal(t, map[string]string{"a": "a_value"}, grandparent.Values())
		require.Equal(t, map[string]string{"a": "a_value", "b": "new_b_value"}, parent.Values())
		require.Equal(t, map[string]string{"a": "a_value", "b": "new_b_value", "c": "c_value"}, child.Values())
	})
}

func TestRetrieveJobVariablesNames(t *testing.T) {
	tests := []struct {
		name        string
		envVars     map[string]string
		expected    []string
		expectedErr bool
	}{
		{
			name: "no job vars env variable",
			envVars: map[string]string{
				"PATH": "/usr/bin",
				"HOME": "/home/user",
			},
		},
		{
			name: "empty job vars list",
			envVars: map[string]string{
				runnerJobVarsNames: "",
			},
			expected: []string{},
		},
		{
			name: "single job variable",
			envVars: map[string]string{
				runnerJobVarsNames: encodeJobVars("VAR1"),
			},
			expected: []string{"VAR1"},
		},
		{
			name: "multiple job variables",
			envVars: map[string]string{
				runnerJobVarsNames: encodeJobVars("VAR1;VAR2;VAR3"),
			},
			expected: []string{"VAR1", "VAR2", "VAR3"},
		},
		{
			name: "raw multiple job variables",
			envVars: map[string]string{
				runnerJobVarsNames: "VAR1;VAR2;VAR3",
			},
			expectedErr: true,
		},
		{
			name: "malformed base64",
			envVars: map[string]string{
				runnerJobVarsNames: "invalid!!!base64",
			},
			expectedErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for key, value := range tt.envVars {
				require.NoError(t, os.Setenv(key, value))
			}
			defer func() {
				for key := range tt.envVars {
					_ = os.Unsetenv(key)
				}
			}()

			names, err := retrieveJobVariablesNames()

			if tt.expectedErr {
				require.Error(t, err)
				return
			}

			require.ElementsMatch(t, tt.expected, slices.Collect(maps.Keys(names)))
			require.NoError(t, err)
		})
	}
}

func TestNewEnvironmentFromOS(t *testing.T) {
	tests := []struct {
		name            string
		envVars         map[string]string
		expectedEnvVars map[string]string
		expectedErr     bool
	}{
		{
			name:            "no job vars env variable",
			envVars:         map[string]string{"VAR1": "value1"},
			expectedEnvVars: map[string]string{"VAR1": "value1"},
		},
		{
			name: "empty job vars list",
			envVars: map[string]string{
				"VAR1":             "value1",
				runnerJobVarsNames: "",
			},
			expectedEnvVars: map[string]string{"VAR1": "value1"},
		},
		{
			name: "single job variable",
			envVars: map[string]string{
				"VAR1":             "value1",
				runnerJobVarsNames: encodeJobVars("VAR1"),
			},
			expectedEnvVars: map[string]string{},
		},
		{
			name: "multiple job variables",
			envVars: map[string]string{
				"VAR1":             "value1",
				"VAR2":             "value2",
				"VAR3":             "value3",
				runnerJobVarsNames: encodeJobVars("VAR1;VAR2;"),
			},
			expectedEnvVars: map[string]string{"VAR3": "value3"},
		},
		{
			name: "raw multiple job variables",
			envVars: map[string]string{
				"VAR1":             "value1",
				"VAR2":             "value2",
				"VAR3":             "value3",
				runnerJobVarsNames: "VAR1;VAR2;VAR3",
			},
			expectedErr: true,
		},
		{
			name: "malformed base64",
			envVars: map[string]string{
				runnerJobVarsNames: "invalid!!!base64",
			},
			expectedErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			osEnv := map[string]string{}
			for _, env := range os.Environ() {
				if key, value, found := strings.Cut(env, "="); found {
					osEnv[key] = value
				}
			}

			for name, value := range tt.envVars {
				require.NoError(t, os.Setenv(name, value))
				t.Cleanup(func() { _ = os.Unsetenv(name) })
			}

			env, err := NewEnvironmentFromOS()

			if tt.expectedErr {
				require.Error(t, err)
				return
			}

			require.NoError(t, err)

			envValues := env.Values()
			maps.DeleteFunc(envValues, func(key string, value string) bool { _, ok := osEnv[key]; return ok })
			require.Equal(t, tt.expectedEnvVars, envValues)
		})
	}
}

func TestUngzipString(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		expected  string
		wantError bool
	}{
		{
			name:     "valid gzip data",
			input:    encodeJobVars("VAR1;VAR2"),
			expected: "VAR1;VAR2",
		},
		{
			name:      "invalid base64",
			input:     "!!!invalid!!!",
			expected:  "",
			wantError: true,
		},
		{
			name:      "invalid gzip data",
			input:     base64.StdEncoding.EncodeToString([]byte("not gzip")),
			expected:  "",
			wantError: true,
		},
		{
			name:      "empty string",
			input:     "",
			expected:  "",
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := ungzipString(tt.input)

			if tt.wantError {
				require.Error(t, err)
			}

			require.Equal(t, tt.expected, result)
		})
	}
}

// Helper function to encode job variable names
func encodeJobVars(names string) string {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	_, _ = gz.Write([]byte(names))
	_ = gz.Close()
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}
