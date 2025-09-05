//go:build !integration

package helpers_test

import (
	"bytes"
	"flag"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli"
	"gitlab.com/gitlab-org/gitlab-runner/commands/helpers"
)

func TestGitCredHelper(t *testing.T) {
	tests := []struct {
		name           string
		cliArgs        []string
		envValue       string
		expectedOutput string
	}{
		{
			name: "no cli arg",
		},
		{
			name:    "not a 'get' call",
			cliArgs: []string{"some", "random", "args"},
		},
		{
			name:           "empty env value",
			cliArgs:        []string{"get"},
			expectedOutput: "username=gitlab-ci-token\npassword=\n",
		},
		{
			name:           "env value",
			cliArgs:        []string{"get"},
			envValue:       "some-token",
			expectedOutput: "username=gitlab-ci-token\npassword=some-token\n",
		},
		{
			name:           "additional args are ignored",
			cliArgs:        []string{"get", "foo", "bar"},
			envValue:       "some-other-token",
			expectedOutput: "username=gitlab-ci-token\npassword=some-other-token\n",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			stdout := &bytes.Buffer{}
			cliContext := cliContextWithArgs(t, test.cliArgs)
			envGetter := func(varName string) string {
				assert.Equal(t, "CI_JOB_TOKEN", varName, "envGetter was called for unexpected var name")
				return test.envValue
			}

			gch := helpers.GitCredHelper{
				EnvGetter: envGetter,
				Stdout:    stdout,
			}

			gch.Execute(cliContext)
			assert.Equal(t, test.expectedOutput, stdout.String(), "git cred helper produced unexpected output")
		})
	}
}

func cliContextWithArgs(t *testing.T, args []string) *cli.Context {
	t.Helper()

	set := flag.NewFlagSet(t.Name(), flag.PanicOnError)
	require.NoError(t, set.Parse(args), "setting up cli args")
	return cli.NewContext(nil, set, nil)
}
