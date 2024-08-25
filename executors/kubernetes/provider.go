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
		return common.NewNoopStore(), nil
	}

	var jobStore common.JobStore
	var err error
	switch config.Store.Name {
	case "file":
		jobStore, err = common.NewJobFileStore(config.Store.File.Path)
	default:
		return nil, fmt.Errorf("invalid store name %q", config.Store.Name)
	}

	if err != nil {
		fmt.Println("Store create err", err)
		return nil, nil
	}

	return common.NewStore(jobStore), nil
}
