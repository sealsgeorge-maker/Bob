//go:build !integration

package stages

import (
	"bytes"
	"os/exec"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/functions/concrete/run/env"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/test/console"
)

func stdout(e *env.Env) string {
	return e.Stdout.(*bytes.Buffer).String()
}

func stderr(e *env.Env) string {
	return e.Stderr.(*bytes.Buffer).String()
}

func testShells(t *testing.T) []string {
	t.Helper()

	candidates := []string{"bash", "pwsh", "powershell"}

	var shells []string
	for _, s := range candidates {
		if _, err := exec.LookPath(s); err == nil {
			shells = append(shells, s)
		}
	}

	if len(shells) == 0 {
		t.Skip("no supported shell found on PATH")
	}

	return shells
}

func TestStep_ScriptOutput(t *testing.T) {
	tests := map[string]struct {
		lines          []string
		envVars        map[string]string
		gitLabEnv      map[string]string
		shellCmd       map[string][]string // per-shell overrides for lines
		contains       []string
		notContains    []string
		scriptSections bool
	}{
		"executes multiple lines": {
			lines:    []string{"echo hello", "echo world"},
			contains: []string{"hello", "world"},
		},
		"echoes commands with dollar prefix": {
			lines:    []string{"echo actual_output"},
			contains: []string{"$ echo actual_output", "actual_output"},
		},
		"collapses multi-line commands": {
			lines:    []string{"echo first\necho second"},
			contains: []string{"collapsed multi-line command", "first", "second"},
		},
		"multiline with script sections": {
			lines:          []string{"echo first\necho second"},
			scriptSections: true,
			contains:       []string{"section_start:", "section_end:", "first", "second"},
			notContains:    []string{"collapsed multi-line command", "$(date +%s)", "$([DateTimeOffset]"},
		},
		"passes environment variables": {
			envVars: map[string]string{"MY_VAR": "hello_from_env"},
			shellCmd: map[string][]string{
				"bash":       {"echo $MY_VAR"},
				"pwsh":       {"echo $env:MY_VAR"},
				"powershell": {"echo $env:MY_VAR"},
			},
			contains: []string{"hello_from_env"},
		},
		"GitLabEnv overrides base env": {
			envVars:   map[string]string{"MY_VAR": "base_value"},
			gitLabEnv: map[string]string{"MY_VAR": "gitlab_value"},
			shellCmd: map[string][]string{
				"bash":       {"echo $MY_VAR"},
				"pwsh":       {"echo $env:MY_VAR"},
				"powershell": {"echo $env:MY_VAR"},
			},
			contains:    []string{"gitlab_value"},
			notContains: []string{"base_value"},
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			for _, shell := range testShells(t) {
				t.Run(shell, func(t *testing.T) {
					e := newTestEnv(t, shell)

					for k, v := range tc.envVars {
						e.Env[k] = v
					}
					for k, v := range tc.gitLabEnv {
						e.GitLabEnv[k] = v
					}

					lines := tc.lines
					if perShell, ok := tc.shellCmd[shell]; ok {
						lines = perShell
					}

					step := Step{
						Step:           "test",
						Script:         lines,
						OnSuccess:      true,
						OnFailure:      true,
						ScriptSections: tc.scriptSections,
					}
					err := step.Run(t.Context(), e)
					require.NoError(t, err)

					output := stdout(e)
					for _, s := range tc.contains {
						assert.Contains(t, output, s)
					}
					for _, s := range tc.notContains {
						assert.NotContains(t, output, s)
					}
				})
			}
		})
	}
}

func TestStep_ErrorBehavior(t *testing.T) {
	tests := map[string]struct {
		lines             []string
		allowFailure      bool
		bashExitCodeCheck bool
		skipPwsh          bool
		expectError       bool
		contains          []string
		notContains       []string
	}{
		"stops on error": {
			lines:       []string{"exit 1", "echo should_not_appear"},
			expectError: true,
			notContains: []string{"should_not_appear"},
		},
		"allow_failure is not honored on step": {
			// Matches abstract shell, which also ignores AllowFailure on
			// script steps. Documents the gap (real behaviour is "step
			// failure propagates regardless"); revisit when per-step
			// allow_failure semantics are defined runner-wide.
			lines:        []string{"exit 1"},
			allowFailure: true,
			expectError:  true,
		},
		"empty script is a no-op": {
			lines:       []string{},
			expectError: false,
		},
		"preserves exit code with BashExitCodeCheck": {
			lines:             []string{"(exit 42) || true", "echo exit_was_$?"},
			bashExitCodeCheck: true,
			skipPwsh:          true,
			expectError:       false,
			contains:          []string{"exit_was_0"},
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			for _, shell := range testShells(t) {
				if tc.skipPwsh && (shell == "pwsh" || shell == "powershell") {
					continue
				}

				t.Run(shell, func(t *testing.T) {
					e := newTestEnv(t, shell)

					step := Step{
						Step:              "test",
						Script:            tc.lines,
						AllowFailure:      tc.allowFailure,
						BashExitCodeCheck: tc.bashExitCodeCheck,
						OnSuccess:         true,
						OnFailure:         true,
					}

					err := step.Run(t.Context(), e)

					if tc.expectError {
						require.Error(t, err)
					} else {
						require.NoError(t, err)
					}

					output := stdout(e)
					for _, s := range tc.contains {
						assert.Contains(t, output, s)
					}
					for _, s := range tc.notContains {
						assert.NotContains(t, output, s)
					}
				})
			}
		})
	}
}

func TestStep_ConditionalExecution(t *testing.T) {
	tests := map[string]struct {
		onSuccess  bool
		onFailure  bool
		jobSuccess bool
		expectRun  bool
	}{
		"OnSuccess only, job succeeded": {
			onSuccess:  true,
			onFailure:  false,
			jobSuccess: true,
			expectRun:  true,
		},
		"OnSuccess only, job failed": {
			onSuccess:  true,
			onFailure:  false,
			jobSuccess: false,
			expectRun:  false,
		},
		"OnFailure only, job failed": {
			onSuccess:  false,
			onFailure:  true,
			jobSuccess: false,
			expectRun:  true,
		},
		"OnFailure only, job succeeded": {
			onSuccess:  false,
			onFailure:  true,
			jobSuccess: true,
			expectRun:  false,
		},
		"always (both), job succeeded": {
			onSuccess:  true,
			onFailure:  true,
			jobSuccess: true,
			expectRun:  true,
		},
		"always (both), job failed": {
			onSuccess:  true,
			onFailure:  true,
			jobSuccess: false,
			expectRun:  true,
		},
		"never (neither), job succeeded": {
			onSuccess:  false,
			onFailure:  false,
			jobSuccess: true,
			expectRun:  false,
		},
		"never (neither), job failed": {
			onSuccess:  false,
			onFailure:  false,
			jobSuccess: false,
			expectRun:  false,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			for _, shell := range testShells(t) {
				t.Run(shell, func(t *testing.T) {
					e := newTestEnv(t, shell)

					if tc.jobSuccess {
						e.SetStatus(env.Success)
					} else {
						e.SetStatus(env.Failed)
					}
					step := Step{
						Step:      "test",
						Script:    []string{"echo step_executed"},
						OnSuccess: tc.onSuccess,
						OnFailure: tc.onFailure,
					}

					err := step.Run(t.Context(), e)
					require.NoError(t, err)

					output := stdout(e)
					if tc.expectRun {
						assert.Contains(t, output, "step_executed")
					} else {
						assert.NotContains(t, output, "step_executed")
					}
				})
			}
		})
	}
}

func TestStep_FailureThenCleanup(t *testing.T) {
	for _, shell := range testShells(t) {
		t.Run(shell, func(t *testing.T) {
			e := newTestEnv(t, shell)

			// First step fails
			build := Step{
				Step:      "build",
				Script:    []string{"echo build_ran", "exit 1"},
				OnSuccess: true,
			}
			err := build.Run(t.Context(), e)
			require.Error(t, err)
			assert.Contains(t, stdout(e), "build_ran")

			e.SetStatus(env.Failed)

			// Cleanup step runs on failure
			cleanup := Step{
				Step:      "cleanup",
				Script:    []string{"echo cleanup_ran"},
				OnSuccess: false,
				OnFailure: true,
			}
			err = cleanup.Run(t.Context(), e)
			require.NoError(t, err)
			assert.Contains(t, stdout(e), "cleanup_ran")
		})
	}
}

// TestStep_PowershellUTF8Encoding exercises the two PowerShell encoding
// fixes in this package:
//
//   - scriptwriter prepends the psSetUTF8Encoding preamble inside the
//     generated & { ... } block so [Console]::OutputEncoding is UTF-8
//     before the first user Write-Output / Write-Host (the pipeline
//     writer is cached at first output, so the preamble must run first).
//   - step.shell() writes a UTF-8 BOM at the head of the .ps1 file when
//     shell == "powershell", so Desktop 5.1's file reader decodes the
//     script as UTF-8 instead of the ANSI system codepage (pwsh reads
//     UTF-8 natively, hence Desktop-only).
//
// U+2205 (∅) is the probe glyph: E2 88 85 = 226, 136, 133 in UTF-8. The
// re-exec into a console forced to cp 1252 is what makes FromEnv strictly
// discriminating: on a UTF-8 host (cp 65001) pwsh already defaults
// [Console]::OutputEncoding to UTF-8 and the subtest would pass even
// without the preamble. Probe mechanics and the ANSI-cp/Beta-toggle
// caveat on FromScript: see executors/shell's TestPowershellUTF8Encoding.
func TestStep_PowershellUTF8Encoding(t *testing.T) {
	// PowerShell-only fixes; bash has no Format-Hex / codepage cascade.
	psShells := slices.DeleteFunc(testShells(t), func(s string) bool { return s == "bash" })
	if len(psShells) == 0 {
		t.Skip("no PowerShell shell (pwsh/powershell) on PATH")
	}
	for _, shell := range psShells {
		t.Run(shell, func(t *testing.T) {
			if console.ReExecWithInitialConsoleCP(t, 1252) {
				return
			}
			console.ApplyHelperCPIfChild(t)

			// go test launched from pwsh leaks pwsh's PSModulePath and
			// breaks Desktop's module discovery (Format-Hex becomes
			// unresolvable). It reaches the shell through os.Environ(),
			// the base of env.Command, not through e.Env, so it must be
			// stripped at the process level.
			t.Setenv("PSModulePath", "")

			e := newTestEnv(t, shell)
			e.Env["GL_Test"] = "∅"

			// FromEnv discriminates the scriptwriter preamble on the output
			// path; FromScript discriminates the step.shell() BOM on
			// Desktop's file reader (see the doc comment above).
			step := Step{
				Step: "test",
				Script: []string{
					`echo "FromEnv: ${env:GL_Test} $((${env:GL_Test} | Format-Hex -Encoding UTF8).Bytes -join ', ')"`,
					`$Q_Test_ = '∅'`,
					`echo "FromScript: $Q_Test_ $(($Q_Test_ | Format-Hex -Encoding UTF8).Bytes -join ', ')"`,
				},
				OnSuccess: true,
				OnFailure: true,
			}

			err := step.Run(t.Context(), e)
			require.NoError(t, err, "stderr: %s", stderr(e))

			output := stdout(e)
			assert.Contains(t, output, "FromEnv: ∅ 226, 136, 133", "FromEnv should be ∅ 226, 136, 133")
			assert.Contains(t, output, "FromScript: ∅ 226, 136, 133", "FromScript should be ∅ 226, 136, 133")
		})
	}
}
