package commands_test

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli"

	"gitlab.com/gitlab-org/gitlab-runner/commands"
	"gitlab.com/gitlab-org/gitlab-runner/commands/helpers"
)

func findConfigFlag(t *testing.T, cmd cli.Command) string {
	t.Helper()
	for _, f := range cmd.Flags {
		s := f.String()
		if strings.Contains(s, "--config ") || strings.Contains(s, "-c value") {
			return s
		}
	}
	t.Fatalf("%s: no --config flag found", cmd.Name)
	return ""
}

// TestCommandConstructorsDoNotMutateProcessEnv pins the fix for
// gitlab-runner#39454: no command constructor - manager or helper - may set
// CONFIG_FILE on the process environment. The manager binary, the helper
// binary, and `gitlab-runner steps serve` all share the same import graph,
// and step-runner's NewEnvironmentFromOS() snapshots os.Environ() into the
// builtin context that backs user script execution. Anything we leave in
// the process env at this point leaks into user scripts.
func TestCommandConstructorsDoNotMutateProcessEnv(t *testing.T) {
	saved, had := os.LookupEnv("CONFIG_FILE")
	t.Cleanup(func() {
		if had {
			_ = os.Setenv("CONFIG_FILE", saved)
		} else {
			_ = os.Unsetenv("CONFIG_FILE")
		}
	})
	require.NoError(t, os.Unsetenv("CONFIG_FILE"))

	_ = commands.NewListCommand()
	_ = commands.NewUnregisterCommand(nil)
	_ = commands.NewVerifyCommand(nil)
	_ = commands.NewResetTokenCommand(nil)

	_ = helpers.NewArtifactsDownloaderCommand()
	_ = helpers.NewArtifactsUploaderCommand()
	_ = helpers.NewCacheArchiverCommand()
	_ = helpers.NewCacheExtractorCommand()
	_ = helpers.NewCacheInitCommand()
	_ = helpers.NewHealthCheckCommand()
	_ = helpers.NewProxyExecCommand()
	_ = helpers.NewReadLogsCommand()

	_, set := os.LookupEnv("CONFIG_FILE")
	assert.False(t, set, "command construction must not set CONFIG_FILE; see gitlab-runner#39454")
}

// TestManagerCommandsDefaultConfigFile confirms that the manager-command
// defaults are still surfaced to urfave/cli - the struct field, not the
// process env, is now the carrier.
func TestManagerCommandsDefaultConfigFile(t *testing.T) {
	saved, had := os.LookupEnv("CONFIG_FILE")
	t.Cleanup(func() {
		if had {
			_ = os.Setenv("CONFIG_FILE", saved)
		} else {
			_ = os.Unsetenv("CONFIG_FILE")
		}
	})
	require.NoError(t, os.Unsetenv("CONFIG_FILE"))

	expected := commands.GetDefaultConfigFile()
	require.NotEmpty(t, expected)

	for _, cmd := range []struct {
		name string
		flag string
	}{
		{"list", findConfigFlag(t, commands.NewListCommand())},
		{"verify", findConfigFlag(t, commands.NewVerifyCommand(nil))},
		{"unregister", findConfigFlag(t, commands.NewUnregisterCommand(nil))},
		{"reset-token", findConfigFlag(t, commands.NewResetTokenCommand(nil))},
	} {
		assert.Contains(t, cmd.flag, expected, "%s --config default should render as %q, got %q", cmd.name, expected, cmd.flag)
	}
}

// TestConfigFileEnvOverridesStructDefault locks in the precedence chain:
// a CONFIG_FILE process env value must still override the struct-baked
// default. urfave/cli reads EnvVar inside parseFlags and writes the env
// value back into the struct field, which is the contract this fix relies
// on for the env-override path to keep working.
func TestConfigFileEnvOverridesStructDefault(t *testing.T) {
	saved, had := os.LookupEnv("CONFIG_FILE")
	t.Cleanup(func() {
		if had {
			_ = os.Setenv("CONFIG_FILE", saved)
		} else {
			_ = os.Unsetenv("CONFIG_FILE")
		}
	})

	const override = "/etc/gitlab-runner-test/from-env.toml"
	require.NoError(t, os.Setenv("CONFIG_FILE", override))

	app := cli.NewApp()
	app.Commands = []cli.Command{commands.NewListCommand()}

	flagValue := ""
	for i, c := range app.Commands {
		if c.Name != "list" {
			continue
		}
		originalAction := c.Action
		app.Commands[i].Action = func(ctx *cli.Context) error {
			flagValue = ctx.String("config")
			return nil
		}
		_ = originalAction
	}

	require.NoError(t, app.Run([]string{"gitlab-runner", "list"}))
	assert.Equal(t, override, flagValue, "CONFIG_FILE env must take precedence over the struct default")
}
