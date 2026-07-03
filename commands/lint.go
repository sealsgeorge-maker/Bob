package commands

import (
	"fmt"
	"os"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/sirupsen/logrus"
	"github.com/urfave/cli"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

// LintCommand validates a config.toml file for syntax errors and unknown keys.
type LintCommand struct {
	ConfigFile string `short:"c" long:"config" env:"CONFIG_FILE" description:"Config file"`
}

// NewLintCommand creates the cli.Command for linting a config.toml file.
func NewLintCommand() cli.Command {
	return common.NewCommand("lint", "validate syntax and keys of a config.toml file", &LintCommand{
		ConfigFile: GetDefaultConfigFile(),
	})
}

// Execute runs the lint command.
func (c *LintCommand) Execute(_ *cli.Context) {
	if err := LintConfigFile(c.ConfigFile); err != nil {
		logrus.Fatalln(err)
	}
	logrus.Println("Configuration file is valid.")
}

// LintConfigFile decodes the TOML file and reports any unknown keys.
// Exported so it can be used from tests and other packages.
func LintConfigFile(configFile string) error {
	if _, err := os.Stat(configFile); os.IsNotExist(err) {
		return fmt.Errorf("config file not found: %s", configFile)
	} else if err != nil {
		return fmt.Errorf("accessing config file: %w", err)
	}

	var cfg common.Config
	meta, err := toml.DecodeFile(configFile, &cfg)
	if err != nil {
		return fmt.Errorf("invalid TOML syntax: %w", err)
	}

	undecoded := meta.Undecoded()
	if len(undecoded) == 0 {
		return nil
	}

	var msgs []string
	for _, key := range undecoded {
		msgs = append(msgs, fmt.Sprintf("  unknown key: %s", key))
	}

	return fmt.Errorf(
		"%d unknown key(s) found in %s:\n%s",
		len(undecoded),
		configFile,
		strings.Join(msgs, "\n"),
	)
}
