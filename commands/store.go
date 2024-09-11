package commands

import (
	"gitlab.com/gitlab-org/gitlab-runner/common"
)

func getStore(
	runnerConfig *common.RunnerConfig,
	provider common.ExecutorProvider,
) *common.Store {
	store, err := provider.GetStore(runnerConfig)
	if err != nil {
		runnerConfig.Log().WithError(err).Errorln("Failed to get store...will retry")
	}

	return store
}
