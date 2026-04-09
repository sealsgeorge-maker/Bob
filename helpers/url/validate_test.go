//go:build !integration

package url_helpers

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateURL(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name       string
		urlString  string
		gitlabHost string
		expectErr  bool
		errMsg     string
	}{
		{
			name:       "valid URL with matching gitlab_host",
			urlString:  "https://gitlab.com/api/v4",
			gitlabHost: "gitlab.com",
			expectErr:  false,
		},
		{
			name:       "valid URL without gitlab_host validation",
			urlString:  "https://gitlab.com/api/v4",
			gitlabHost: "",
			expectErr:  false,
		},
		{
			name:       "valid URL with port and matching gitlab_host",
			urlString:  "https://gitlab.com:443/api/v4",
			gitlabHost: "gitlab.com:443",
			expectErr:  false,
		},
		{
			name:       "empty URL string",
			urlString:  "",
			gitlabHost: "",
			expectErr:  true,
			errMsg:     "URL is empty",
		},
		{
			name:       "URL with empty netloc and gitlab_host provided",
			urlString:  "://invalid",
			gitlabHost: "gitlab.com",
			expectErr:  true,
			errMsg:     "URL netloc '' does not match gitlab_host 'gitlab.com'",
		},
		{
			name:       "URL with empty netloc without gitlab_host",
			urlString:  "https://",
			gitlabHost: "",
			expectErr:  true,
			errMsg:     "URL netloc is empty",
		},
		{
			name:       "URL with mismatched gitlab_host",
			urlString:  "https://other.com/api/v4",
			gitlabHost: "gitlab.com",
			expectErr:  true,
			errMsg:     "URL netloc 'other.com' does not match gitlab_host 'gitlab.com'",
		},
		{
			name:       "malformed URL",
			urlString:  "ht!tp://[invalid",
			gitlabHost: "",
			expectErr:  true,
			errMsg:     "Failed to parse URL",
		},
		{
			name:       "URL with path only",
			urlString:  "/api/v4",
			gitlabHost: "",
			expectErr:  true,
			errMsg:     "URL netloc is empty",
		},
		{
			name:       "URL with scheme only",
			urlString:  "https://",
			gitlabHost: "gitlab.com",
			expectErr:  true,
			errMsg:     "URL netloc '' does not match gitlab_host 'gitlab.com'",
		},
		{
			name:       "valid HTTP URL",
			urlString:  "http://example.com",
			gitlabHost: "example.com",
			expectErr:  false,
		},
		{
			name:       "valid URL with subdomain",
			urlString:  "https://git.example.com",
			gitlabHost: "git.example.com",
			expectErr:  false,
		},
		{
			name:       "URL with IP address",
			urlString:  "https://192.168.1.1",
			gitlabHost: "192.168.1.1",
			expectErr:  false,
		},
		{
			name:       "URL with IP address and port",
			urlString:  "https://192.168.1.1:8080",
			gitlabHost: "192.168.1.1:8080",
			expectErr:  false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateURL(tc.urlString, tc.gitlabHost)

			if tc.expectErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.errMsg)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestValidateURLEmptyNetlocWithGitlabHost(t *testing.T) {
	// This test specifically validates the exact error message format
	// for the case where netloc is empty and gitlab_host is provided
	err := ValidateURL("://invalid", "gitlab.com")
	require.Error(t, err)
	assert.Equal(t, "Failed to parse URL: URL netloc '' does not match gitlab_host 'gitlab.com'", err.Error())
}
