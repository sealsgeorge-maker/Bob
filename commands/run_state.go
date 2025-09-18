package commands

import (
	"github.com/sirupsen/logrus"
	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
)

type runState struct {
	store   common.JobStore
	manager *common.DefaultJobManager
}

func newRunState(
	config *common.RunnerConfig, sessionInfo *common.SessionInfo,
	network common.Network, provider common.ExecutorProvider,
) (*runState, error) {
	if !featureflags.IsOn(logrus.WithField("name", featureflags.UseFaultTolerance), featureflags.UseFaultTolerance) {
		return nil, nil
	}

	store, err := provider.GetStore(config)
	if err != nil {
		return nil, err
	}

	manager := common.NewDefaultJobManager(network, store)

	return &runState{
		store:   store,
		manager: manager,
	}, nil
}
