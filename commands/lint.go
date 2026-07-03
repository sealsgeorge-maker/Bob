package commands

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/sirupsen/logrus"
	"github.com/urfave/cli"

	"gitlab.com/gitlab-org/gitlab-runner/commands/internal/configfile"
	"gitlab.com/gitlab-org/gitlab-runner/common"
)

// LintCommand validates a config.toml file for syntax errors, semantic
// (jsonschema) errors, and unknown/misspelled keys.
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

// LintConfigFile validates the given config file by:
//  1. requiring the file to exist (lint deviates from Config.LoadConfig here,
//     which treats a missing file as a soft error - inappropriate for a
//     validator invoked explicitly by the user);
//  2. running the shared configfile loader, which performs TOML decoding and
//     jsonschema-based validation identical to what `run` and `register` do;
//  3. re-decoding metadata only to surface undecoded (unknown / misspelled)
//     keys. Step 3 duplicates only the metadata extraction because
//     BurntSushi/toml exposes Undecoded() solely through the return value of
//     DecodeFile, which the shared loader discards. Extending the shared
//     loader's signature to expose it would touch a core file used by every
//     command; keeping the extra pass local to lint is a smaller, safer change.
func LintConfigFile(configFile string) error {
	if _, err := os.Stat(configFile); errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("config file not found: %s", configFile)
	} else if err != nil {
		return fmt.Errorf("accessing config file: %w", err)
	}

	// Primary validation: shared decoder + jsonschema validation.
	if err := configfile.New(configFile).Load(); err != nil {
		return fmt.Errorf("decoding config: %w", err)
	}

	// Diagnostic pass: capture undecoded (unknown / misspelled) keys.
	var cfg common.Config
	meta, err := toml.DecodeFile(configFile, &cfg)
	if err != nil {
		// The loader above already succeeded, so a syntax error here would be
		// unexpected. Surface it rather than silently swallow.
		return fmt.Errorf("decoding config: %w", err)
	}

	undecoded := meta.Undecoded()
	if len(undecoded) == 0 {
		return nil
	}

	msgs := make([]string, 0, len(undecoded))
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
