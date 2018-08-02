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

type DefaultSignedURLGenerator struct{}

func (dsug *DefaultSignedURLGenerator) GetSignedURL(bucket string, name string, opts *storage.SignedURLOptions) (string, error) {
	return storage.SignedURL(bucket, name, opts)
}

var NewSignedURLGenerator = func() SignedURLGenerator {
	return &DefaultSignedURLGenerator{}
}

type Adapter struct {
	timeout    time.Duration
	config     *common.CacheConfig
	objectName string
}

func (a *Adapter) SetTimeout(timeout time.Duration) {
	a.timeout = timeout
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
		logrus.Errorln("Missing GCS configuration")
		return
	}

	cr, err := NewCredentialsResolver(gcs)
	if err != nil {
		logrus.Errorf("error while initializing GCS credentials resolver: %v", err)
		return
	}

	err = cr.Resolve()
	if err != nil {
		logrus.Errorf("error while resolving GCS credentials: %v", err)
		return
	}

	credentials := cr.Credentials()

	var privateKey []byte
	if credentials.PrivateKey != "" {
		privateKey = []byte(credentials.PrivateKey)
	}

	if gcs.BucketName == "" {
		logrus.Error("BucketName can't be empty")
		return
	}

	generator := NewSignedURLGenerator()
	rawURL, err := generator.GetSignedURL(gcs.BucketName, a.objectName, &storage.SignedURLOptions{
		GoogleAccessID: credentials.AccessID,
		PrivateKey:     privateKey,
		Method:         method,
		Expires:        time.Now().Add(a.timeout),
		ContentType:    contentType,
	})
	if err != nil {
		logrus.Errorf("error while generating GCS pre-signed URL: %v", err)
		return
	}

	URL, err = url.Parse(rawURL)
	if err != nil {
		logrus.Errorf("error while parsing generated URL: %v", err)
		return
	}

	return
}
