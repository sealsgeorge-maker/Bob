package common

import (
	"fmt"
	"net/url"
	"strconv"

	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
	url_helpers "gitlab.com/gitlab-org/gitlab-runner/helpers/url"
)

// credHelperCommand is the shell function used as a git credential helper. It reads CI_JOB_TOKEN from the
// process environment at the moment git asks for credentials, so the raw token is never embedded in config.
// Kept byte-for-byte identical to the constants in shells/abstract.go and
// functions/concrete/run/stages/get_sources.go so FF=true (env-var transport) and FF=false (file transport)
// install the same helper.
const credHelperCommand = `!f(){ if [ "$1" = "get" ] ; then echo "password=${CI_JOB_TOKEN}" ; fi ; } ; f`

const (
	gitConfigCountKey = "GIT_CONFIG_COUNT"
	gitConfigKeyFmt   = "GIT_CONFIG_KEY_%d"
	gitConfigValueFmt = "GIT_CONFIG_VALUE_%d"
)

// gitCredentialEnvVars returns GIT_CONFIG_* environment variables that install the runner's credential helper
// for every git invocation in the job process — including user-authored commands in before_script / script /
// after_script. Returns nil when FF_GIT_URLS_WITHOUT_TOKENS is off, in which case callers fall back to the
// legacy include.path mechanism that writes the helper into a per-job config file.
//
// Returns nil when the remote URL cannot be parsed, so the legacy file-based path remains active as a
// fallback rather than emitting an unscoped credential helper.
//
// The credential value embeds ${CI_JOB_TOKEN} as a shell reference; git resolves it via sh -c at the moment a
// credential is requested. The literal token never appears in the returned variables.
//
// If the existing variables already declare a user-supplied GIT_CONFIG_COUNT with N entries, runner entries
// are appended at indices N, N+1, ... and the count is updated to N + runner_count. Per git's evaluation
// order later entries take precedence, so runner's keys win for the keys it sets while the user remains free
// to add their own.
func (b *Build) gitCredentialEnvVars(existing spec.Variables) spec.Variables {
	if !b.IsFeatureFlagOn(featureflags.GitURLsWithoutTokens) {
		return nil
	}

	host := b.credentialHelperHost()
	if host == "" {
		return nil
	}

	credSection := "credential." + host
	// The first credential.<host>.helper entry is an empty string, which tells git to reset the
	// helper chain at this URL scope. Without it, helpers configured at broader scopes (e.g. a global
	// credential.helper from the user's git config, or the test infrastructure's caching helper)
	// remain on the chain and would intercept `store` operations, potentially overwriting cached
	// credentials with the runner's job token. This matches what shells.SetupGitCredHelper writes to
	// the include.path file in the legacy (FF=false / URL-parse-fail) code path.
	entries := [][2]string{
		{credSection + ".helper", ""},
		{credSection + ".helper", credHelperCommand},
		{credSection + ".username", "gitlab-ci-token"},
		{"credential.interactive", "never"},
	}

	userCount := 0
	if v := existing.Value(gitConfigCountKey); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			userCount = n
		}
	}

	// Raw: true is critical here for two reasons:
	//   1. The helper value contains "$1" (the shell positional parameter passed by git to the helper
	//      function), which Variables.Expand would otherwise mangle into "" because Variables.value
	//      treats "1" as a shell special variable and returns empty. The resulting [ "" = "get" ]
	//      comparison is always false, so the helper would never emit a password and git would fall
	//      back to a terminal prompt.
	//   2. The helper value also references ${CI_JOB_TOKEN}; without Raw the expansion would bake the
	//      literal token into the env var value, leaking it into the job process environment where
	//      any subprocess could read it via `env`. With Raw, the env var holds the helper definition
	//      verbatim and the shell resolves ${CI_JOB_TOKEN} at credential-request time from its own
	//      runtime env.
	out := make(spec.Variables, 0, len(entries)*2+1)
	for i, e := range entries {
		idx := userCount + i
		out = append(out,
			spec.Variable{Key: fmt.Sprintf(gitConfigKeyFmt, idx), Value: e[0], Public: true, Internal: true, Raw: true},
			spec.Variable{Key: fmt.Sprintf(gitConfigValueFmt, idx), Value: e[1], Public: true, Internal: true, Raw: true},
		)
	}
	out = append(out, spec.Variable{
		Key: gitConfigCountKey, Value: strconv.Itoa(userCount + len(entries)), Public: true, Internal: true, Raw: true,
	})

	return out
}

// WillEmitGitCredentialEnvVars reports whether GetAllVariables will inject GIT_CONFIG_* environment
// variables for the credential helper. Callers in the shells / step-runner paths use this to decide
// whether the legacy file-based credential helper write (.git config -f extConfigFile ...) can be
// skipped — when env vars are emitted the file write is redundant and writes credential helper config
// to disk unnecessarily.
//
// Returns true iff FF_GIT_URLS_WITHOUT_TOKENS is on AND the build's clone URL is parseable. When false,
// callers must fall back to the file-based mechanism so the credential helper still gets installed.
func (b *Build) WillEmitGitCredentialEnvVars() bool {
	return b.IsFeatureFlagOn(featureflags.GitURLsWithoutTokens) && b.credentialHelperHost() != ""
}

// credentialHelperHost returns "<scheme>://<host>" for use as the git credential.<host>.* config scope. It
// mirrors the host-selection rule in GitAuthHelper.GetRemoteURL (Runner.CloneURL wins over GitInfo.RepoURL)
// but does NOT route through urlHelper, because urlHelper.GetRemoteURL ultimately calls GetAllVariables —
// which would recurse when this helper is invoked from inside GetAllVariables itself. Returns "" when no
// usable URL is configured or when parsing fails.
func (b *Build) credentialHelperHost() string {
	candidates := []string{}
	if b.Runner != nil {
		candidates = append(candidates, b.Runner.CloneURL)
	}
	candidates = append(candidates, b.GitInfo.RepoURL)

	for _, raw := range candidates {
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || u.Scheme == "" || u.Host == "" {
			continue
		}
		return url_helpers.OnlySchemeAndHost(u).String()
	}
	return ""
}
