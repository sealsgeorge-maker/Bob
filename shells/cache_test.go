package shells

import (
	"net/url"
	"testing"
	"time"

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
				Runner: &common.RunnerConfig{
					RunnerSettings: common.RunnerSettings{
						Cache: &common.CacheConfig{},
					},
				},
			}
			key := "key"

			var adapter cache.Adapter
			if tc.adapterExists {
				a := new(cache.MockAdapter)
				a.On(tc.mockedOperation).Return(tc.adapterURL)
				defer a.AssertExpectations(t)

				adapter = a
			}

			cache.Factory = func(cacheConfig *common.CacheConfig, timeout time.Duration, objectName string) cache.Adapter {
				return adapter
			}

			generatedURL := tc.testedOperation(build, key)
			assert.Equal(t, tc.expectedURL, generatedURL)
		})
	}
}

func defaultCacheConfig() *common.CacheConfig {
	return &common.CacheConfig{
		Type:           "test",
		BucketName:     "test-bucket",
		BucketLocation: "test-location",
	}
}

func defaultBuild(cacheConfig *common.CacheConfig) *common.Build {
	return &common.Build{
		JobResponse: common.JobResponse{
			JobInfo: common.JobInfo{
				ProjectID: 10,
			},
			RunnerInfo: common.RunnerInfo{
				Timeout: 3600,
			},
		},
		Runner: &common.RunnerConfig{
			RunnerCredentials: common.RunnerCredentials{
				Token: "longtoken",
			},
			RunnerSettings: common.RunnerSettings{
				Cache: cacheConfig,
			},
		},
	}
}

func TestGenerateObjectNameWhenKeyIsEmptyResultIsAlsoEmpty(t *testing.T) {
	s3Cache := defaultCacheConfig()
	s3CacheBuild := defaultBuild(s3Cache)

	url := generateObjectName(s3CacheBuild, s3Cache, "")
	assert.Empty(t, url)
}

func TestGetCacheObjectName(t *testing.T) {
	s3Cache := defaultCacheConfig()
	s3CacheBuild := defaultBuild(s3Cache)

	url := generateObjectName(s3CacheBuild, s3Cache, "key")
	assert.Equal(t, "runner/longtoke/project/10/key", url)
}

func TestGetCacheObjectNameWhenPathIsSetThenUrlContainsIt(t *testing.T) {
	s3Cache := defaultCacheConfig()
	s3Cache.Path = "whatever"
	s3CacheBuild := defaultBuild(s3Cache)

	url := generateObjectName(s3CacheBuild, s3Cache, "key")
	assert.Equal(t, "whatever/runner/longtoke/project/10/key", url)
}

func TestGetCacheObjectNameWhenPathHasMultipleSegmentIsSetThenUrlContainsIt(t *testing.T) {
	s3Cache := defaultCacheConfig()
	s3Cache.Path = "some/other/path/goes/here"
	s3CacheBuild := defaultBuild(s3Cache)

	url := generateObjectName(s3CacheBuild, s3Cache, "key")
	assert.Equal(t, "some/other/path/goes/here/runner/longtoke/project/10/key", url)
}

func TestGetCacheObjectNameWhenPathIsNotSetThenUrlDoesNotContainIt(t *testing.T) {
	s3Cache := defaultCacheConfig()
	s3Cache.Path = ""
	s3CacheBuild := defaultBuild(s3Cache)

	url := generateObjectName(s3CacheBuild, s3Cache, "key")
	assert.Equal(t, "runner/longtoke/project/10/key", url)
}

func TestGetCacheObjectNameWhenSharedFlagIsFalseThenRunnerSegmentExistsInTheUrl(t *testing.T) {
	s3Cache := defaultCacheConfig()
	s3Cache.Shared = false
	s3CacheBuild := defaultBuild(s3Cache)

	url := generateObjectName(s3CacheBuild, s3Cache, "key")
	assert.Equal(t, "runner/longtoke/project/10/key", url)
}

func TestGetCacheObjectNameWhenSharedFlagIsFalseThenRunnerSegmentShouldNotBePresent(t *testing.T) {
	s3Cache := defaultCacheConfig()
	s3Cache.Shared = true
	s3CacheBuild := defaultBuild(s3Cache)

	url := generateObjectName(s3CacheBuild, s3Cache, "key")
	assert.Equal(t, "project/10/key", url)
}
