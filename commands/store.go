package commands

import (
	"github.com/sirupsen/logrus"
	"gitlab.com/gitlab-org/gitlab-runner/common"
)

func getStore(
	runnerConfig *common.RunnerConfig,
	provider common.ExecutorProvider,
	log *logrus.Entry,
) *common.Store {
	var store *common.Store
	var err error

	for i := 0; i < 3; i++ {
		store, err = provider.GetStore(runnerConfig)
		if err != nil {
			log.WithError(err).Errorln("Failed to get store...will retry")
			continue
		}

		break
	}

	return store
}
