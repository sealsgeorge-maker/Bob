//go:build !integration

package common

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
)

const (
	testJobToken  = "secret-job-token"
	testRepoURL   = "https://gitlab-ci-token:" + testJobToken + "@gitlab.example.com/group/project.git"
	testCloneURL  = "https://gitlab.example.com"
	testProjPath  = "group/project"
	testHostKey   = "credential.https://gitlab.example.com"
	testCustomURL = "https://custom-gitlab.test:8443/group/project.git"
	testCustomKey = "credential.https://custom-gitlab.test:8443"
)

func newBuildForCredHelperTest(t *testing.T, repoURL string, ffOn bool) *Build {
	t.Helper()
	build := &Build{
		Runner: &RunnerConfig{
			RunnerSettings: RunnerSettings{
				CloneURL: testCloneURL,
			},
		},
		Job: spec.Job{
			Token: testJobToken,
			GitInfo: spec.GitInfo{
				RepoURL: repoURL,
			},
			Variables: spec.Variables{
				{Key: "CI_PROJECT_PATH", Value: testProjPath},
			},
		},
	}
	build.Runner.FeatureFlags = map[string]bool{
		featureflags.GitURLsWithoutTokens: ffOn,
	}
	return build
}

func TestGitCredentialEnvVars_FeatureFlagOff(t *testing.T) {
	build := newBuildForCredHelperTest(t, testRepoURL, false)

	got := build.gitCredentialEnvVars(nil)

	assert.Nil(t, got, "no GIT_CONFIG_* variables should be emitted when FF is off")
}

func TestGitCredentialEnvVars_FeatureFlagOn(t *testing.T) {
	build := newBuildForCredHelperTest(t, testRepoURL, true)

	got := build.gitCredentialEnvVars(nil)

	require.NotNil(t, got)
	assert.Equal(t, "4", got.Value(gitConfigCountKey), "count should reflect 4 runner entries")
	// indices 0 and 1 BOTH set credential.<host>.helper — the first is empty to reset the helper
	// chain at the host scope, the second is the actual runner helper. spec.Variables.Value returns
	// the last value for a key, so we check both indices' KEY columns and assert the VALUE columns
	// against the raw slice (since the index-1 VALUE wins by key lookup).
	assert.Equal(t, testHostKey+".helper", got.Value("GIT_CONFIG_KEY_0"))
	assert.Equal(t, testHostKey+".helper", got.Value("GIT_CONFIG_KEY_1"))
	for _, v := range got {
		switch v.Key {
		case "GIT_CONFIG_VALUE_0":
			assert.Empty(t, v.Value, "the chain-reset entry value must be empty")
		case "GIT_CONFIG_VALUE_1":
			assert.Equal(t, credHelperCommand, v.Value)
		}
	}
	assert.Equal(t, testHostKey+".username", got.Value("GIT_CONFIG_KEY_2"))
	assert.Equal(t, "gitlab-ci-token", got.Value("GIT_CONFIG_VALUE_2"))
	assert.Equal(t, "credential.interactive", got.Value("GIT_CONFIG_KEY_3"))
	assert.Equal(t, "never", got.Value("GIT_CONFIG_VALUE_3"))
}

func TestGitCredentialEnvVars_TokenNeverEmbedded(t *testing.T) {
	build := newBuildForCredHelperTest(t, testRepoURL, true)

	got := build.gitCredentialEnvVars(nil)

	require.NotNil(t, got)
	for _, v := range got {
		assert.NotContains(t, v.Value, testJobToken,
			"raw job token must never appear in any GIT_CONFIG_* value (key=%s)", v.Key)
	}
	// the helper at index 1 (after the chain-reset at index 0) must still reference the env var so
	// git resolves it at request time
	assert.Contains(t, got.Value("GIT_CONFIG_VALUE_1"), "${CI_JOB_TOKEN}")
}

func TestGitCredentialEnvVars_HostScopedToCustomURL(t *testing.T) {
	build := newBuildForCredHelperTest(t, testCustomURL, true)
	// CloneURL on the runner takes precedence when set; clear it so RepoURL drives host detection.
	build.Runner.RunnerSettings.CloneURL = ""

	got := build.gitCredentialEnvVars(nil)

	require.NotNil(t, got)
	assert.Equal(t, testCustomKey+".helper", got.Value("GIT_CONFIG_KEY_0"),
		"credential scope must be derived from the actual remote host (including non-default port)")
	assert.Equal(t, testCustomKey+".username", got.Value("GIT_CONFIG_KEY_2"),
		"username entry sits at index 2 because indices 0 and 1 are the helper-reset and helper-add")
}

func TestGitCredentialEnvVars_MergesWithUserSuppliedCount(t *testing.T) {
	build := newBuildForCredHelperTest(t, testRepoURL, true)

	existing := spec.Variables{
		{Key: gitConfigCountKey, Value: "2"},
		{Key: "GIT_CONFIG_KEY_0", Value: "protocol.file.allow"},
		{Key: "GIT_CONFIG_VALUE_0", Value: "always"},
		{Key: "GIT_CONFIG_KEY_1", Value: "user.email"},
		{Key: "GIT_CONFIG_VALUE_1", Value: "ci@example.com"},
	}

	got := build.gitCredentialEnvVars(existing)

	require.NotNil(t, got)
	assert.Equal(t, "6", got.Value(gitConfigCountKey),
		"final count must be user_count (2) + runner_count (4)")
	// Runner entries land at indices 2..5 so user's entries at 0, 1 are preserved.
	// Indices 2 and 3 are both the helper-key (reset then add).
	assert.Equal(t, testHostKey+".helper", got.Value("GIT_CONFIG_KEY_2"))
	assert.Equal(t, testHostKey+".helper", got.Value("GIT_CONFIG_KEY_3"))
	assert.Equal(t, testHostKey+".username", got.Value("GIT_CONFIG_KEY_4"))
	assert.Equal(t, "credential.interactive", got.Value("GIT_CONFIG_KEY_5"))
	// Helper must not collide with user-supplied indices
	for _, v := range got {
		assert.NotEqual(t, "GIT_CONFIG_KEY_0", v.Key, "must not overwrite user's index 0")
		assert.NotEqual(t, "GIT_CONFIG_KEY_1", v.Key, "must not overwrite user's index 1")
	}
}

func TestGitCredentialEnvVars_InvalidUserCountTreatedAsZero(t *testing.T) {
	build := newBuildForCredHelperTest(t, testRepoURL, true)

	tests := map[string]string{
		"non-numeric":     "abc",
		"negative":        "-1",
		"empty":           "",
		"zero":            "0",
		"leading garbage": "2x",
	}
	for name, badCount := range tests {
		t.Run(name, func(t *testing.T) {
			existing := spec.Variables{{Key: gitConfigCountKey, Value: badCount}}
			got := build.gitCredentialEnvVars(existing)
			require.NotNil(t, got)
			assert.Equal(t, "4", got.Value(gitConfigCountKey),
				"invalid user count must fall back to 0; runner emits its own 4 entries")
			assert.Equal(t, testHostKey+".helper", got.Value("GIT_CONFIG_KEY_0"))
		})
	}
}

func TestGitCredentialEnvVars_AllVariablesPublicAndInternal(t *testing.T) {
	// Both flags are needed so the variables flow into the job process environment via
	// spec.Variables.PublicOrInternal(). A regression here would silently break propagation.
	build := newBuildForCredHelperTest(t, testRepoURL, true)

	got := build.gitCredentialEnvVars(nil)

	require.NotNil(t, got)
	for _, v := range got {
		assert.True(t, v.Public, "variable %s must be Public", v.Key)
		assert.True(t, v.Internal, "variable %s must be Internal", v.Key)
		assert.False(t, v.File, "variable %s must not be a file-type variable", v.Key)
	}
}

func TestWillEmitGitCredentialEnvVars(t *testing.T) {
	tests := map[string]struct {
		ffOn     bool
		repoURL  string
		cloneURL string
		want     bool
	}{
		"FF off, valid URL":          {ffOn: false, repoURL: testRepoURL, cloneURL: testCloneURL, want: false},
		"FF on, valid URL":           {ffOn: true, repoURL: testRepoURL, cloneURL: testCloneURL, want: true},
		"FF on, empty URLs":          {ffOn: true, repoURL: "", cloneURL: "", want: false},
		"FF on, malformed repo URL":  {ffOn: true, repoURL: "https://[invalid/", cloneURL: "", want: false},
		"FF on, falls back to clone": {ffOn: true, repoURL: "https://[invalid/", cloneURL: testCloneURL, want: true},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			build := newBuildForCredHelperTest(t, tc.repoURL, tc.ffOn)
			build.Runner.RunnerSettings.CloneURL = tc.cloneURL

			assert.Equal(t, tc.want, build.WillEmitGitCredentialEnvVars())
		})
	}
}

func TestGitCredentialEnvVars_KeysHaveExpectedShape(t *testing.T) {
	build := newBuildForCredHelperTest(t, testRepoURL, true)

	got := build.gitCredentialEnvVars(nil)

	require.NotNil(t, got)
	for _, v := range got {
		if v.Key == gitConfigCountKey {
			continue
		}
		assert.True(t,
			strings.HasPrefix(v.Key, "GIT_CONFIG_KEY_") || strings.HasPrefix(v.Key, "GIT_CONFIG_VALUE_"),
			"unexpected variable key: %s", v.Key)
	}
}
