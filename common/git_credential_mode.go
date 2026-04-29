package common

import (
	"strings"

	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
)

// ResolveGitCredentialMode returns the effective GitCredentialMode for a build.
//
// Resolution precedence, highest to lowest:
//
//  1. GIT_CREDENTIAL_MODE CI variable (per-job override)
//  2. git_credential_mode in [[runners]] config.toml
//  3. FF_GIT_URLS_WITHOUT_TOKENS feature flag (deprecated, kept for
//     backwards compatibility): when on, equivalent to "helper".
//  4. GitCredentialModeEmbed (default)
//
// Unknown / empty values fall through to the next layer rather than failing
// the build, so an unknown CI variable doesn't lock a user out.
func (b *Build) ResolveGitCredentialMode() GitCredentialMode {
	if v := strings.ToLower(b.GetAllVariables().Value("GIT_CREDENTIAL_MODE")); v != "" {
		if m, ok := parseGitCredentialMode(v); ok {
			return m
		}
	}

	if m := b.Runner.RunnerSettings.GitCredentialMode; m != "" {
		if parsed, ok := parseGitCredentialMode(string(m)); ok {
			return parsed
		}
	}

	if b.IsFeatureFlagOn(featureflags.GitURLsWithoutTokens) {
		return GitCredentialModeHelper
	}

	return GitCredentialModeEmbed
}

// UseGitCredentialHelper is a convenience wrapper around ResolveGitCredentialMode
// for the common case of "do we install a credential helper?". It exists so
// callers don't have to repeat the equality check, and so the legacy
// IsFeatureFlagOn(GitURLsWithoutTokens) call sites can be migrated incrementally.
func (b *Build) UseGitCredentialHelper() bool {
	return b.ResolveGitCredentialMode() == GitCredentialModeHelper
}

func parseGitCredentialMode(v string) (GitCredentialMode, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case string(GitCredentialModeEmbed):
		return GitCredentialModeEmbed, true
	case string(GitCredentialModeHelper):
		return GitCredentialModeHelper, true
	default:
		return "", false
	}
}
