package s3

import (
	"bytes"
	"testing"
	"time"

	"github.com/minio/minio-go/pkg/credentials"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

var defaultTimeout = 1 * time.Hour

func deprecatedS3CacheFactory() *common.CacheConfig {
	return &common.CacheConfig{
		Type:           "s3",
		ServerAddress:  "server.com",
		AccessKey:      "access",
		SecretKey:      "key",
		BucketName:     "test",
		BucketLocation: "location",
	}
}

func defaultS3CacheFactory() *common.CacheConfig {
	return &common.CacheConfig{
		Type: "s3",
		S3: &common.CacheS3Config{
			ServerAddress:  "server.com",
			AccessKey:      "access",
			SecretKey:      "key",
			BucketName:     "test",
			BucketLocation: "location"},
	}
}

func iamS3CacheFactory(t *testing.T) (*common.CacheConfig, *mockFakeIAMCredentialsProvider) {
	cacheConfig := defaultS3CacheFactory()
	cacheConfig.S3.ServerAddress = ""
	cacheConfig.S3.AccessKey = ""
	cacheConfig.S3.SecretKey = ""

	iamProvider := &mockFakeIAMCredentialsProvider{}
	iamFactory = func() *credentials.Credentials {
		return credentials.New(iamProvider)
	}

	return cacheConfig, iamProvider
}

func TestS3CacheUploadURL(t *testing.T) {
	s3Cache := defaultS3CacheFactory()
	s3Cache.S3.Insecure = false

	adapter := new(Adapter)
	adapter.SetTimeout(defaultTimeout)
	adapter.SetConfig(s3Cache)
	adapter.SetObjectName("key")
	url := adapter.GetUploadURL()

	require.NotNil(t, url)
	assert.Equal(t, s3Cache.S3.ServerAddress, url.Host)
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

	s3Cache.S3.Insecure = false

	adapter := new(Adapter)
	adapter.SetTimeout(defaultTimeout)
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
	s3Cache.S3.Insecure = true

	adapter := new(Adapter)
	adapter.SetTimeout(defaultTimeout)
	adapter.SetConfig(s3Cache)
	adapter.SetObjectName("key")
	url := adapter.GetUploadURL()

	require.NotNil(t, url)
	assert.Equal(t, s3Cache.S3.ServerAddress, url.Host)
	assert.Regexp(t, "^http://", url)
}

func TestS3CacheDownloadURL(t *testing.T) {
	s3Cache := defaultS3CacheFactory()
	s3Cache.S3.Insecure = false

	adapter := new(Adapter)
	adapter.SetTimeout(defaultTimeout)
	adapter.SetConfig(s3Cache)
	adapter.SetObjectName("key")
	url := adapter.GetDownloadURL()

	require.NotNil(t, url)
	assert.Equal(t, s3Cache.S3.ServerAddress, url.Host)
	assert.Regexp(t, "^https://", url)
}

func TestS3CacheDownloadInsecureURL(t *testing.T) {
	s3Cache := defaultS3CacheFactory()
	s3Cache.S3.Insecure = true

	adapter := new(Adapter)
	adapter.SetTimeout(defaultTimeout)
	adapter.SetConfig(s3Cache)
	adapter.SetObjectName("key")
	url := adapter.GetDownloadURL()

	require.NotNil(t, url)
	assert.Equal(t, s3Cache.S3.ServerAddress, url.Host)
	assert.Regexp(t, "^http://", url)
}

func runOnHijackedLogrusOutput(t *testing.T, handler func(t *testing.T, output *bytes.Buffer)) {
	oldOutput := logrus.StandardLogger().Out
	defer func() { logrus.StandardLogger().Out = oldOutput }()

	buf := bytes.NewBuffer([]byte{})
	logrus.StandardLogger().Out = buf

	handler(t, buf)
}

func TestS3DeprecatedConfigFormatDetection(t *testing.T) {
	runOnHijackedLogrusOutput(t, func(t *testing.T, output *bytes.Buffer) {
		s3Cache := deprecatedS3CacheFactory()

		adapter := new(Adapter)
		adapter.SetTimeout(defaultTimeout)
		adapter.SetConfig(s3Cache)
		adapter.SetObjectName("key")

		url := adapter.GetDownloadURL()

		assert.NotNil(t, url)
		assert.Contains(t, output.String(), "Runner uses S3 caching with deprecated configuration format")
	})
}

func TestNoConfiguration(t *testing.T) {
	runOnHijackedLogrusOutput(t, func(t *testing.T, output *bytes.Buffer) {
		oldDeprecatedConfigHandler := deprecatedConfigHandler
		defer func() {
			deprecatedConfigHandler = oldDeprecatedConfigHandler
		}()
		deprecatedConfigHandler = func(config *common.CacheConfig) *common.CacheConfig {
			return config
		}

		s3Cache := defaultS3CacheFactory()
		s3Cache.S3 = nil

		adapter := new(Adapter)
		adapter.SetTimeout(defaultTimeout)
		adapter.SetConfig(s3Cache)
		adapter.SetObjectName("key")

		url := adapter.GetDownloadURL()

		assert.Nil(t, url)
		assert.Contains(t, output.String(), "Missing S3 configuration")
	})
}
