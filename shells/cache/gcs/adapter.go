package gcs

import (
	"net/http"
	"net/url"
	"time"

	"cloud.google.com/go/storage"

	"github.com/sirupsen/logrus"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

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
		logrus.Warningln("Missing GCS credentials")
		return
	}

	var privateKey []byte
	if gcs.PrivateKey != "" {
		privateKey = []byte(gcs.PrivateKey)
	}

	rawURL, err := storage.SignedURL(a.config.BucketName, a.objectName, &storage.SignedURLOptions{
		GoogleAccessID: gcs.AccessID,
		PrivateKey:     privateKey,
		Method:         method,
		Expires:        time.Now().Add(time.Duration(a.build.RunnerInfo.Timeout) * time.Second),
		ContentType:    contentType,
	})

	if err != nil {
		logrus.Warningln(err)
		return
	}

	URL, err = url.Parse(rawURL)
	if err != nil {
		logrus.Warningln(err)
		return
	}

	return
}
