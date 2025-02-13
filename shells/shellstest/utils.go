package shellstest

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/helpers"
	"gitlab.com/gitlab-org/gitlab-runner/shells"
	"gitlab.com/gitlab-org/gitlab-runner/shells/runnershell"
)

type shellWriterFactory func() shells.ShellWriter

func OnEachShell(t *testing.T, f func(t *testing.T, shell string)) {
	shells := []string{"bash", "powershell", "pwsh", "runnershell:bash", "runnershell:pwsh", "runnershell:powershell"}

	for _, shell := range shells {
		t.Run(shell, func(t *testing.T) {
			if strings.HasPrefix(shell, "runnershell:") {
				_, name, _ := strings.Cut(shell, ":")
				helpers.SkipIntegrationTests(t, name)
			} else {
				helpers.SkipIntegrationTests(t, shell)
			}

			f(t, shell)
		})
	}
}

func OnEachShellWithWriter(t *testing.T, f func(t *testing.T, shell string, writer shells.ShellWriter)) {
	writers := map[string]shellWriterFactory{
		"bash": func() shells.ShellWriter {
			return &shells.BashWriter{}
		},
		"powershell": func() shells.ShellWriter {
			return &shells.PsWriter{Shell: "powershell", EOL: "\r\n"}
		},
		"pwsh": func() shells.ShellWriter {
			return &shells.PsWriter{Shell: "pwsh", EOL: "\n"}
		},
		"runnershell": func() shells.ShellWriter {
			return &runnershell.Writer{}
		},
	}

	OnEachShell(t, func(t *testing.T, shell string) {
		writer, ok := writers[shell]
		require.True(t, ok, "Missing factory for %s", shell)

		f(t, shell, writer())
	})
}
