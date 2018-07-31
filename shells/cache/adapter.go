package cache

import (
	"net/url"
	"time"

	"github.com/sirupsen/logrus"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/shells/cache/gcs"
	"gitlab.com/gitlab-org/gitlab-runner/shells/cache/s3"
)

type Adapter interface {
	SetConfig(config *common.CacheConfig)
	SetTimeout(timeout time.Duration)
	SetObjectName(objectName string)
	GetDownloadURL() *url.URL
	GetUploadURL() *url.URL
}

type initializer func() Adapter

var adapters = map[string]initializer{
	"s3":  func() Adapter { return new(s3.Adapter) },
	"gcs": func() Adapter { return new(gcs.Adapter) },
}

var Factory = func(cacheConfig *common.CacheConfig, timeout time.Duration, objectName string) Adapter {
	init, ok := adapters[cacheConfig.Type]
	if !ok {
		logrus.Errorf("Cache adapter of type '%s' is unknown", cacheConfig.Type)
		return nil
	}

	adapter := init()
	adapter.SetConfig(cacheConfig)
	adapter.SetTimeout(timeout)
	adapter.SetObjectName(objectName)

	return adapter
}
