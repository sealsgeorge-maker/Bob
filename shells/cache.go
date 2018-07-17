package shells

import (
	"net/url"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/shells/cache"
)

func getCacheDownloadURL(build *common.Build, key string) (url *url.URL) {
	adapter := cache.Factory(build, key)
	if adapter == nil {
		return
	}

	return adapter.GetDownloadURL()
}

func getCacheUploadURL(build *common.Build, key string) (url *url.URL) {
	adapter := cache.Factory(build, key)
	if adapter == nil {
		return
	}

	return adapter.GetUploadURL()
}
