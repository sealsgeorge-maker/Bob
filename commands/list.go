package commands

import (
	"os"
	"path/filepath"

	"github.com/sirupsen/logrus"
	"github.com/urfave/cli"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

type ListCommand struct {
	configOptions

	UseExecutablePath bool `long:"exec-path" description:"Instructs GitLab Runner to use the executable path to get the config.toml"`
}

func (c *ListCommand) Execute(context *cli.Context) {
	if c.UseExecutablePath {
		if exeDir, err := os.Executable(); err == nil {
			if path, err := filepath.EvalSymlinks(exeDir); err == nil {
				c.configOptions.ConfigFile = filepath.Join(filepath.Dir(path), "config.toml")
			}
		}
	}
	err := c.loadConfig()
	if err != nil {
		logrus.Warningln(err)
		return
	}

	logrus.WithFields(logrus.Fields{
		"ConfigFile": c.ConfigFile,
	}).Println("Listing configured runners")

	for _, runner := range c.getConfig().Runners {
		logrus.WithFields(logrus.Fields{
			"Executor": runner.RunnerSettings.Executor,
			"Token":    runner.RunnerCredentials.Token,
			"URL":      runner.RunnerCredentials.URL,
		}).Println(runner.Name)
	}
}

func init() {
	common.RegisterCommand2("list", "List all configured runners", &ListCommand{
		UseExecutablePath: false,
	})
}
