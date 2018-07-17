package cache

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

func TestFactoryCreateExisting(t *testing.T) {
	tests := map[string]struct {
		key         string
		expectedNil bool
	}{
		"key-is-not-empty": {key: "key", expectedNil: false},
		"key-is-empty":     {key: "", expectedNil: true},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			adapterMock := new(MockAdapter)

			adapters = map[string]initializer{
				"test": func() Adapter { return adapterMock },
			}

			config := &common.CacheConfig{
				Type: "test",
			}
			build := &common.Build{
				Runner: &common.RunnerConfig{},
			}
			build.Runner.Cache = config

			if test.key != "" {
				adapterMock.On("SetBuild", build).Once()
				adapterMock.On("SetConfig", config).Once()
				adapterMock.On("SetObjectName", mock.Anything).Once()
			}
			defer adapterMock.AssertExpectations(t)

			adapter := Factory(build, test.key)

			if test.expectedNil {
				assert.Nil(t, adapter)
			} else {
				assert.Equal(t, adapterMock, adapter)
			}
		})
	}
}

func TestFactoryCreateUnexisting(t *testing.T) {
	adapters = map[string]initializer{}

	config := &common.CacheConfig{
		Type: "test",
	}
	build := &common.Build{
		Runner: &common.RunnerConfig{},
	}
	build.Runner.Cache = config

	adapter := Factory(build, "key")
	assert.Nil(t, adapter)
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
