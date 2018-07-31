package shells

import (
	"net/url"
	"path"
	"strconv"

	"github.com/sirupsen/logrus"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/shells/cache"
)

func getCacheConfig(build *common.Build) *common.CacheConfig {
	if build == nil || build.Runner == nil || build.Runner.Cache == nil {
		return nil
	}

	return build.Runner.Cache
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

func onAdapter(build *common.Build, key string, handler func(adapter cache.Adapter) *url.URL) *url.URL {
	config := getCacheConfig(build)
	if config == nil {
		logrus.Warnln("Cache config not defined. Skipping cache operation.")
		return nil
	}

	objectName := generateObjectName(build, config, key)
	if objectName == "" {
		logrus.Warnln("ObjectName is empty. Skipping adapter selection.")
		return nil
	}

	adapter := cache.Factory(config, build.GetBuildTimeout(), objectName)
	if adapter == nil {
		return nil
	}

	return handler(adapter)
}

func getCacheDownloadURL(build *common.Build, key string) *url.URL {
	return onAdapter(build, key, func(adapter cache.Adapter) *url.URL {
		return adapter.GetDownloadURL()
	})
}

func getCacheUploadURL(build *common.Build, key string) *url.URL {
	return onAdapter(build, key, func(adapter cache.Adapter) *url.URL {
		return adapter.GetUploadURL()
	})
}
