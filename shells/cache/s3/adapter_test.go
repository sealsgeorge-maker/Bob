package s3

import (
	"testing"

	"github.com/minio/minio-go/pkg/credentials"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

func defaultS3CacheFactory() *common.CacheConfig {
	return &common.CacheConfig{
		Type:           "s3",
		ServerAddress:  "server.com",
		AccessKey:      "access",
		SecretKey:      "key",
		BucketName:     "test",
		BucketLocation: "location",
	}
}

func iamS3CacheFactory(t *testing.T) (*common.CacheConfig, *mockFakeIAMCredentialsProvider) {
	cacheConfig := defaultS3CacheFactory()
	cacheConfig.ServerAddress = ""
	cacheConfig.AccessKey = ""
	cacheConfig.SecretKey = ""

	iamProvider := &mockFakeIAMCredentialsProvider{}
	iamFactory = func() *credentials.Credentials {
		return credentials.New(iamProvider)
	}

	return cacheConfig, iamProvider
}

func defaults3CacheBuild(cacheConfig *common.CacheConfig) *common.Build {
	return &common.Build{
		JobResponse: common.JobResponse{
			RunnerInfo: common.RunnerInfo{
				Timeout: 3600,
			},
		},
		Runner: &common.RunnerConfig{
			RunnerSettings: common.RunnerSettings{
				Cache: cacheConfig,
			},
		},
	}
}

func TestS3CacheUploadURL(t *testing.T) {
	s3Cache := defaultS3CacheFactory()
	s3Cache.Insecure = false
	s3CacheBuild := defaults3CacheBuild(s3Cache)

	adapter := new(Adapter)
	adapter.SetBuild(s3CacheBuild)
	adapter.SetConfig(s3Cache)
	adapter.SetObjectName("key")
	url := adapter.GetUploadURL()

	require.NotNil(t, url)
	assert.Equal(t, s3Cache.ServerAddress, url.Host)
	assert.Regexp(t, "^https://", url)
	assert.Contains(t, url.String(), "X-Amz-Credential=access%2F")
}

func TestS3CacheUploadURLForIamCredentials(t *testing.T) {
	s3Cache, iamProvider := iamS3CacheFactory(t)

	fakeValue := credentials.Value{
		AccessKeyID:     "access-from-iam",
		SecretAccessKey: "secret-from-iam",
	}
	iamProvider.On("Retrieve").Return(fakeValue, nil).Once()
	iamProvider.On("IsExpired").Return(false)
	defer iamProvider.AssertExpectations(t)

	s3Cache.Insecure = false
	s3CacheBuild := defaults3CacheBuild(s3Cache)

	adapter := new(Adapter)
	adapter.SetBuild(s3CacheBuild)
	adapter.SetConfig(s3Cache)
	adapter.SetObjectName("key")
	url := adapter.GetUploadURL()

	require.NotNil(t, url)
	assert.Equal(t, "test.s3.amazonaws.com", url.Host)
	assert.Regexp(t, "^https://", url)
	assert.Contains(t, url.String(), "X-Amz-Credential=access-from-iam%2F")
}

func TestS3CacheUploadInsecureURL(t *testing.T) {
	s3Cache := defaultS3CacheFactory()
	s3Cache.Insecure = true
	s3CacheBuild := defaults3CacheBuild(s3Cache)

	adapter := new(Adapter)
	adapter.SetBuild(s3CacheBuild)
	adapter.SetConfig(s3Cache)
	adapter.SetObjectName("key")
	url := adapter.GetUploadURL()

	require.NotNil(t, url)
	assert.Equal(t, s3Cache.ServerAddress, url.Host)
	assert.Regexp(t, "^http://", url)
}

func TestS3CacheDownloadURL(t *testing.T) {
	s3Cache := defaultS3CacheFactory()
	s3Cache.Insecure = false
	s3CacheBuild := defaults3CacheBuild(s3Cache)

	adapter := new(Adapter)
	adapter.SetBuild(s3CacheBuild)
	adapter.SetConfig(s3Cache)
	adapter.SetObjectName("key")
	url := adapter.GetDownloadURL()

	require.NotNil(t, url)
	assert.Equal(t, s3Cache.ServerAddress, url.Host)
	assert.Regexp(t, "^https://", url)
}

func TestS3CacheDownloadInsecureURL(t *testing.T) {
	s3Cache := defaultS3CacheFactory()
	s3Cache.Insecure = true
	s3CacheBuild := defaults3CacheBuild(s3Cache)

	adapter := new(Adapter)
	adapter.SetBuild(s3CacheBuild)
	adapter.SetConfig(s3Cache)
	adapter.SetObjectName("key")
	url := adapter.GetDownloadURL()

	require.NotNil(t, url)
	assert.Equal(t, s3Cache.ServerAddress, url.Host)
	assert.Regexp(t, "^http://", url)
}
