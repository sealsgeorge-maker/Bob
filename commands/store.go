package commands

import (
	"encoding/json"
	"fmt"

	"github.com/sirupsen/logrus"
	"github.com/urfave/cli"
	"gitlab.com/gitlab-org/gitlab-runner/common"
)

type StoreListJobsCommand struct {
	configOptions

	Runner string `short:"r" long:"runner" env:"RUNNER" description:"The name of the runner"`
}

func (c *StoreListJobsCommand) Execute(context *cli.Context) {
	err := c.loadConfig()
	if err != nil {
		logrus.Warningln(err)
		return
	}

	var runner *common.RunnerConfig
	for _, r := range c.getConfig().Runners {
		if r.Name == c.Runner {
			runner = r
			break
		}
	}

	if runner == nil {
		logrus.Fatalln(fmt.Sprintf("Runner %q not found", c.Runner))
	}

	provider := common.GetExecutorProvider(runner.Executor)
	if provider == nil {
		logrus.Fatalln(fmt.Sprintf("Executor %q is not known", runner.Executor))
	}

	store := getStore(runner, provider)
	jobs, err := store.Job().List()
	if err != nil {
		logrus.Fatalln(err)
	}

	if len(jobs) == 0 {
		return
	}

	jobsJSON, err := json.Marshal(jobs)
	if err != nil {
		logrus.Fatalln(err)
	}

	fmt.Println(string(jobsJSON))
}

func getStore(
	runnerConfig *common.RunnerConfig,
	provider common.ExecutorProvider,
) *common.Store {
	var store *common.Store
	var err error

	for i := 0; i < 3; i++ {
		store, err = provider.GetStore(runnerConfig)
		if err != nil {
			runnerConfig.Log().WithError(err).Errorln("Failed to get store...will retry")
			continue
		}

		break
	}

	return store
}

func init() {
	common.RegisterCommand2("store-list-jobs", "List jobs in a store", &StoreListJobsCommand{})
}
