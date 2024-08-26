package executors

import (
	"errors"
	"fmt"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

type DefaultExecutorProvider struct {
	Creator          func() common.Executor
	FeaturesUpdater  func(features *common.FeaturesInfo)
	ConfigUpdater    func(input *common.RunnerConfig, output *common.ConfigInfo)
	SupportedStores  []string
	DefaultShellName string
}

func (e DefaultExecutorProvider) CanCreate() bool {
	return e.Creator != nil
}

func (e DefaultExecutorProvider) Create() common.Executor {
	if e.Creator == nil {
		return nil
	}
	return e.Creator()
}

func (e DefaultExecutorProvider) Acquire(config *common.RunnerConfig) (common.ExecutorData, error) {
	return nil, nil
}

func (e DefaultExecutorProvider) Release(config *common.RunnerConfig, data common.ExecutorData) {}

func (e DefaultExecutorProvider) GetFeatures(features *common.FeaturesInfo) error {
	if e.FeaturesUpdater == nil {
		return errors.New("cannot evaluate features")
	}

	e.FeaturesUpdater(features)
	return nil
}

func (e DefaultExecutorProvider) GetConfigInfo(input *common.RunnerConfig, output *common.ConfigInfo) {
	if e.ConfigUpdater == nil {
		return
	}

	e.ConfigUpdater(input, output)
}

func (e DefaultExecutorProvider) GetDefaultShell() string {
	return e.DefaultShellName
}

func (e DefaultExecutorProvider) GetSupportedStores() []string {
	return e.SupportedStores
}

func (e DefaultExecutorProvider) GetStore(config *common.RunnerConfig) *common.Store {
	noop := common.NewNoopStore()

	if config.Store == nil || config.Store.Name == "" {
		return noop
	}

	var found bool
	for _, store := range e.GetSupportedStores() {
		if store == config.Store.Name {
			found = true
			break
		}
	}

	if !found {
		// TODO: warn
		fmt.Println("Store is not supported by executor", config.Store.Name)
		return noop
	}

	var jobStore common.JobStore
	var err error
	switch config.Store.Name {
	case "file":
		jobStore, err = common.NewJobFileStore(config.Store.File.Path)
	}

	if err != nil {
		// TODO: warn
		fmt.Println("Store create err", err)
		return noop
	}

	return common.NewStore(jobStore)
}
