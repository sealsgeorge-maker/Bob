package cache

import (
	"net/url"
	"path"
	"strconv"

	"github.com/sirupsen/logrus"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/shells/cache/gcs"
	"gitlab.com/gitlab-org/gitlab-runner/shells/cache/s3"
)

type Adapter interface {
	SetBuild(build *common.Build)
	SetConfig(config *common.CacheConfig)
	SetObjectName(objectName string)
	GetDownloadURL() *url.URL
	GetUploadURL() *url.URL
}

type initializer func() Adapter

var adapters = map[string]initializer{
	"s3":  func() Adapter { return new(s3.Adapter) },
	"gcs": func() Adapter { return new(gcs.Adapter) },
}

var Factory = func(build *common.Build, key string) Adapter {
	defined, config := cacheConfig(build)
	if !defined {
		logrus.Debugln("Cache config not defined. Skipping adapter selection.")
		return nil
	}

	init, ok := adapters[config.Type]
	if !ok {
		logrus.Errorf("Cache adapter of type '%s' is unknown", config.Type)
		return nil
	}

	objectName := generateObjectName(build, config, key)
	if objectName == "" {
		logrus.Debugln("ObjectName is empty. Skipping adapter selection.")
		return nil
	}

	adapter := init()
	adapter.SetBuild(build)
	adapter.SetConfig(config)
	adapter.SetObjectName(objectName)

	return adapter
}

func cacheConfig(build *common.Build) (defined bool, config *common.CacheConfig) {
	if build == nil || build.Runner == nil || build.Runner.Cache == nil {
		defined = false
		return
	}

	defined = true
	config = build.Runner.Cache

	return
}

func generateObjectName(build *common.Build, config *common.CacheConfig, key string) string {
	if key == "" {
		return ""
	}

	runnerSegment := ""
	if !config.Shared {
		runnerSegment = path.Join("runner", build.Runner.ShortDescription())
	}

	return path.Join(config.Path, runnerSegment, "project", strconv.Itoa(build.JobInfo.ProjectID), key)
}
