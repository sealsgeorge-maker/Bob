package kubernetes

import (
	"fmt"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/executors"
)

type executorProvider struct {
	executors.DefaultExecutorProvider
}

func (e executorProvider) GetStore(config *common.RunnerConfig) (*common.Store, error) {
	if config.Store == nil || config.Store.Name == "" {
		return common.NewStore(common.NoopJobStore{}), nil
	}

	var jobStore common.JobStore
	switch config.Store.Name {
	case "file":
		jobStore = common.NewFileJobStore(config.Store.File.Path, config)
	default:
		return nil, fmt.Errorf("invalid store name %q", config.Store.Name)
	}

	return common.NewStore(jobStore), nil
}
