package s3

import (
	"net/url"
	"time"

	"github.com/minio/minio-go"
	"github.com/minio/minio-go/pkg/credentials"
	"github.com/sirupsen/logrus"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

type fakeIAMCredentialsProvider interface {
	credentials.Provider
}

var iamFactory = func() *credentials.Credentials {
	return credentials.NewIAM("")
}

type s3URLGenerator func(scl *minio.Client, bucketName string, objectName string, expires time.Duration) (*url.URL, error)

type Adapter struct {
	timeout    time.Duration
	config     *common.CacheConfig
	objectName string
}

func (a *Adapter) SetTimeout(timeout time.Duration) {
	a.timeout = timeout
}

func (a *Adapter) SetConfig(config *common.CacheConfig) {
	a.config = deprecatedConfigHandler(config)
}

func (a *Adapter) SetObjectName(objectName string) {
	a.objectName = objectName
}

func (a *Adapter) GetDownloadURL() *url.URL {
	return a.getS3URL(getS3DownloadURL)
}

func getS3DownloadURL(scl *minio.Client, bucketName string, objectName string, expires time.Duration) (*url.URL, error) {
	return scl.PresignedGetObject(bucketName, objectName, expires, nil)
}

func (a *Adapter) GetUploadURL() *url.URL {
	return a.getS3URL(getS3UploadURL)
}

func getS3UploadURL(scl *minio.Client, bucketName string, objectName string, expires time.Duration) (*url.URL, error) {
	return scl.PresignedPutObject(bucketName, objectName, expires)
}

func (a *Adapter) getS3URL(generator s3URLGenerator) (url *url.URL) {
	s3 := a.config.S3
	if s3 == nil {
		logrus.Errorln("Missing S3 configuration")
		return
	}

	scl, err := a.getCacheStorageClient(s3)
	if err != nil {
		logrus.Errorf("error while creating S3 cache storage client: %v", err)
		return
	}

	url, err = generator(scl, s3.BucketName, a.objectName, a.timeout)
	if err != nil {
		logrus.Errorf("error while generating S3 pre-signed URL: %v", err)
		return
	}
	return
}

func (a *Adapter) getCacheStorageClient(s3 *common.CacheS3Config) (scl *minio.Client, err error) {
	// If the server address or credentials aren't specified then use IAM
	// instance profile credentials and talk to "real" S3.
	if s3.ServerAddress == "" || s3.AccessKey == "" || s3.SecretKey == "" {
		iam := iamFactory()
		scl, err = minio.NewWithCredentials("s3.amazonaws.com", iam, true, "")
	} else {
		scl, err = minio.New(s3.ServerAddress, s3.AccessKey, s3.SecretKey, !s3.Insecure)
	}

	if err != nil {
		return
	}

	scl.SetCustomTransport(&bucketLocationTripper{s3.BucketLocation})

	return
}

var deprecatedConfigHandler = func(config *common.CacheConfig) *common.CacheConfig {
	if config.S3 != nil {
		return config
	}

	logrus.Warningln("Runner uses S3 caching with deprecated configuration format")
	logrus.Warningln("Support for deprecated format will be removed in GitLab Runner 12.0")

	config.S3 = &common.CacheS3Config{
		ServerAddress:  config.ServerAddress,
		AccessKey:      config.AccessKey,
		SecretKey:      config.SecretKey,
		BucketName:     config.BucketName,
		BucketLocation: config.BucketLocation,
		Insecure:       config.Insecure,
	}

	return config
}
