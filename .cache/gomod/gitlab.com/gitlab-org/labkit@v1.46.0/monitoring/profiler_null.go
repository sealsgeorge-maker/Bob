//go:build !continuous_profiler_stackdriver

package monitoring

import (
	"os"

	"gitlab.com/gitlab-org/labkit/log"
)

func initProfiler(_ profilerOpts) {
	if _, ok := os.LookupEnv(ProfilerEnvKey); !ok {
		return
	}

	log.Info("Continuous profiling has been disabled at build time. To enable it, rebuild with the 'continuous_profiler_stackdriver' build tag: go build -tags=continuous_profiler_stackdriver")
}
