//go:build !integration

package url_helpers

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateURL(t *testing.T) {
	testCases := []struct {
		name        string
		url         string
		gitlabHost  string
		expectedErr string
	}{
		{
			name:       "valid URL with matching host",
			url:        "https://gitlab.com/api/v4/",
			gitlabHost: "gitlab.com",
		},
		{
			name:       "valid URL with matching host and port",
			url:        "https://gitlab.example.com:8080/api/v4/",
			gitlabHost: "gitlab.example.com:8080",
		},
		{
			name:       "valid URL with http scheme",
			url:        "http://gitlab.com/api/v4/",
			gitlabHost: "gitlab.com",
		},
		{
			name:        "URL with empty netloc",
			url:         "http:///path",
			gitlabHost:  "example.com",
			expectedErr: "failed to parse URL: URL netloc '' does not match gitlab_host 'example.com'",
		},
		{
			name:        "URL with mismatched host",
			url:         "https://different.com/api/v4/",
			gitlabHost:  "gitlab.com",
			expectedErr: "failed to parse URL: URL netloc 'different.com' does not match gitlab_host 'gitlab.com'",
		},
		{
			name:        "URL with mismatched port",
			url:         "https://gitlab.com:8080/api/v4/",
			gitlabHost:  "gitlab.com",
			expectedErr: "failed to parse URL: URL netloc 'gitlab.com:8080' does not match gitlab_host 'gitlab.com'",
		},
		{
			name:        "invalid URL",
			url:         "\n",
			gitlabHost:  "gitlab.com",
			expectedErr: "failed to parse URL:",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateURL(tc.url, tc.gitlabHost)

			if tc.expectedErr != "" {
				require.Error(t, err)
				assert.ErrorContains(t, err, tc.expectedErr)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}
