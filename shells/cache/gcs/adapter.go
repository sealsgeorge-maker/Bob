package gcs

import (
	"net/http"
	"net/url"
	"time"

	"cloud.google.com/go/storage"
	"github.com/sirupsen/logrus"
	"gitlab.com/gitlab-org/gitlab-runner/common"
)

type SignedURLGenerator interface {
	GetSignedURL(bucket string, name string, opts *storage.SignedURLOptions) (string, error)
}

type DefaultSignedURLGenerator struct {}

func(dsug *DefaultSignedURLGenerator) GetSignedURL(bucket string, name string, opts *storage.SignedURLOptions) (string, error) {
	return storage.SignedURL(bucket, name, opts)
}

var NewSignedURLGenerator = func() SignedURLGenerator {
	return &DefaultSignedURLGenerator{}
}

type Adapter struct {
	build      *common.Build
	config     *common.CacheConfig
	objectName string
}

func (a *Adapter) SetBuild(build *common.Build) {
	a.build = build
}

func (a *Adapter) SetConfig(config *common.CacheConfig) {
	a.config = config
}

func (a *Adapter) SetObjectName(objectName string) {
	a.objectName = objectName
}

func (a *Adapter) GetDownloadURL() *url.URL {
	return a.getGCSURL(http.MethodGet, "")
}

func (a *Adapter) GetUploadURL() *url.URL {
	return a.getGCSURL(http.MethodPut, "application/octet-stream")
}

func (a *Adapter) getGCSURL(method string, contentType string) (URL *url.URL) {
	gcs := a.config.GCS
	if gcs == nil {
		logrus.Warningln("Missing GCS configuration")
		return
	}

	cr, err := NewCredentialsResolver(gcs)
	if err != nil {
		logrus.Errorf("error while initializing credentials resolver: %v", err)
		return
	}

	err = cr.Resolve()
	if err != nil {
		logrus.Errorf("error while resolving Google Cloud Storage credentials: %v", err)
		return
	}

	credentials := cr.Credentials()

	var privateKey []byte
	if credentials.PrivateKey != "" {
		privateKey = []byte(credentials.PrivateKey)
	}

	generator := NewSignedURLGenerator()
	rawURL, err := generator.GetSignedURL(a.config.BucketName, a.objectName, &storage.SignedURLOptions{
		GoogleAccessID: credentials.AccessID,
		PrivateKey:     privateKey,
		Method:         method,
		Expires:        time.Now().Add(time.Duration(a.build.RunnerInfo.Timeout) * time.Second),
		ContentType:    contentType,
	})
	if err != nil {
		logrus.Errorf("error while generating pre-signed URL for Google Cloud Storage operation: %v", err)
		return
	}

	URL, err = url.Parse(rawURL)
	if err != nil {
		logrus.Errorf("error while parsing generated URL: %v", err)
		return
	}

	return
}
