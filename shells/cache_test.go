package shells

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/shells/cache"
)

func TestCacheOperations(t *testing.T) {
	type test struct {
		testedOperation func(build *common.Build, key string) (url *url.URL)
		mockedOperation string
		adapterExists   bool
		adapterURL      *url.URL
		expectedURL     *url.URL
	}

	exampleURL, err := url.Parse("example.com")
	require.NoError(t, err)

	tests := map[string]test{
		"download-url-adapter-exists": {
			testedOperation: getCacheDownloadURL,
			mockedOperation: "GetDownloadURL",
			adapterExists:   true,
			adapterURL:      exampleURL,
			expectedURL:     exampleURL,
		},
		"upload-url-adapter-exists": {
			testedOperation: getCacheUploadURL,
			mockedOperation: "GetUploadURL",
			adapterExists:   true,
			adapterURL:      exampleURL,
			expectedURL:     exampleURL,
		},
		"download-url-adapter-doesnt-exists": {
			testedOperation: getCacheDownloadURL,
			mockedOperation: "GetDownloadURL",
			adapterExists:   false,
			adapterURL:      exampleURL,
			expectedURL:     nil,
		},
		"upload-url-adapter-doesnt-exists": {
			testedOperation: getCacheUploadURL,
			mockedOperation: "GetUploadURL",
			adapterExists:   false,
			adapterURL:      exampleURL,
			expectedURL:     nil,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			build := &common.Build{
				Runner: &common.RunnerConfig{},
			}
			key := "key"

			var adapter cache.Adapter
			if tc.adapterExists {
				a := new(cache.MockAdapter)
				a.On(tc.mockedOperation).Return(tc.adapterURL)
				defer a.AssertExpectations(t)

				adapter = a
			}

			cache.Factory = func(build *common.Build, key string) cache.Adapter {
				return adapter
			}

			generatedURL := tc.testedOperation(build, key)
			assert.Equal(t, tc.expectedURL, generatedURL)
		})
	}
}
