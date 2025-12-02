package commands

import (
	"bytes"
	"fmt"

	"github.com/sirupsen/logrus"
	"github.com/urfave/cli"
	"gitlab.com/gitlab-org/gitlab-runner/commands/internal/configfile"
	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/store"
)

type StoreListJobsCommand struct {
	ConfigFile string `short:"c" long:"config" env:"CONFIG_FILE" description:"Config file"`
	Runner     string `short:"r" long:"runner" env:"RUNNER" description:"The name of the runner"`
	JobID      int64  `short:"j" long:"job-id" env:"JOB_ID" description:"Get specific job by ID"`
}

func (c *StoreListJobsCommand) Execute(_ *cli.Context) {
	cfg := configfile.New(c.ConfigFile)

	var runner *common.RunnerConfig
	if err := cfg.Load(configfile.WithMutateOnLoad(func(config *common.Config) error {
		for _, r := range config.Runners {
			if c.Runner == "" || r.Name == c.Runner {
				runner = r
				break
			}
		}
		return nil
	})); err != nil {
		logrus.Fatalln("failed to load config:", err)
	}

	if runner == nil {
		logrus.Fatalln(fmt.Sprintf("runner %q not found", c.Runner))
	}

	provider := common.GetExecutorProvider(runner.Executor)
	if provider == nil {
		logrus.Fatalln(fmt.Sprintf("executor %q is not known", runner.Executor))
	}

	jobStore, err := provider.GetStore(runner)
	if err != nil {
		logrus.Fatalln("failed to get store for runner:", err)
	}

	if c.JobID > 0 {
		c.printSpecificJob(jobStore)
	} else {
		c.printAllJobs(jobStore)
	}
}

func (c *StoreListJobsCommand) printSpecificJob(jobStore common.JobStore) {
	// Get specific job by ID
	job, err := jobStore.Get(c.JobID)
	if err != nil {
		logrus.Fatalln("failed to get job from store:", err)
	}
	if job == nil {
		logrus.Fatalln(fmt.Sprintf("job with ID %d not found", c.JobID))
	}

	// Sanitize sensitive data
	job.JobResponse.Variables = nil
	job.JobResponse.Credentials = nil
	job.JobResponse.Token = ""

	var buf bytes.Buffer
	if err := (store.JSONJobCodec{}).Encode(&buf, job); err != nil {
		logrus.Fatalln("failed to encode job:", err)
	}

	fmt.Println(buf.String())
}

func (c *StoreListJobsCommand) printAllJobs(jobStore common.JobStore) {
	// List all jobs
	jobs, err := jobStore.List()
	if err != nil {
		logrus.Fatalln("failed to list jobs from store:", err)
	}

	var data [][]byte
	for _, j := range jobs {
		j.JobResponse.Variables = nil
		j.JobResponse.Credentials = nil
		j.JobResponse.Token = ""

		var buf bytes.Buffer
		if err := (store.JSONJobCodec{}).Encode(&buf, j); err != nil {
			logrus.Fatalln("failed to encode job:", err)
		}

		data = append(data, buf.Bytes())
	}

	jsonData := fmt.Sprintf("[%s]", bytes.Join(data, []byte(",")))
	fmt.Println(jsonData)
}

func NewStoreListJobsCommand() cli.Command {
	return common.NewCommand("store-list-jobs", "List jobs in a store in a JSON format", &StoreListJobsCommand{})
}
