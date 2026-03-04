//go:build !integration

package scriptwriter

import (
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildBashScript_Structure(t *testing.T) {
	script := buildBashScript("bash", []string{"echo hello"}, true, false)

	assert.True(t, strings.HasPrefix(script, "#!"), "should start with shebang")
	assert.Contains(t, script, "set -o errexit")
	assert.Contains(t, script, "set +o noclobber")
	assert.Contains(t, script, "trap exit 1 TERM")
	assert.Contains(t, script, "eval")
	assert.Contains(t, script, "exit 0")
}

func TestBuildBashScript_ExitCodeCheck(t *testing.T) {
	with := buildBashScript("bash", []string{"echo a", "echo b"}, true, false)
	without := buildBashScript("bash", []string{"echo a", "echo b"}, false, false)

	// The exit code check is the "if [ ... -ne 0 ]; then exit" pattern.
	// The save/restore around echo (_runner_exit_code=$?) is always present.
	assert.Contains(t, with, "then exit")
	assert.NotContains(t, without, "then exit")
}

func TestBuildBashScript_DebugTrace(t *testing.T) {
	with := buildBashScript("bash", []string{"echo a"}, false, true)
	without := buildBashScript("bash", []string{"echo a"}, false, false)

	assert.Contains(t, with, "set -o xtrace")
	assert.NotContains(t, without, "set -o xtrace")
}

func TestBuildBashScript_EchoesCommands(t *testing.T) {
	script := buildBashScript("bash", []string{"echo hello"}, false, false)

	assert.Contains(t, script, "$ echo hello")
}

func TestBuildBashScript_MultilineCollapsed(t *testing.T) {
	script := buildBashScript("bash", []string{"echo first\necho second"}, false, false)

	assert.Contains(t, script, "$ echo first # collapsed multi-line command")
}

func TestBuildBashScript_PreservesExitCode(t *testing.T) {
	script := buildBashScript("bash", []string{"echo hello"}, false, false)

	// These appear escaped inside the eval wrapper.
	assert.Contains(t, script, "_runner_exit_code=")
	assert.Contains(t, script, "(exit ")
}

func TestBuildBashScript_EmptyLines(t *testing.T) {
	script := buildBashScript("bash", []string{"", "echo hello"}, false, false)

	// Empty lines should not produce an echo.
	assert.NotContains(t, script, "$ \n")
	assert.Contains(t, script, "$ echo hello")
}

func TestBuildPwshScript_Structure(t *testing.T) {
	script := buildPwshScript("pwsh", []string{"echo hello"}, false)

	assert.Contains(t, script, `$ErrorActionPreference = "Stop"`)
	assert.Contains(t, script, "& {")
	assert.Contains(t, script, "}")
}

func TestBuildPwshScript_LineBreaks(t *testing.T) {
	tests := map[string]struct {
		shell   string
		wantEOL string
	}{
		"pwsh on non-windows": {
			shell:   "pwsh",
			wantEOL: "\n",
		},
		"powershell": {
			shell:   "powershell",
			wantEOL: "\r\n",
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if tc.shell == "powershell" && runtime.GOOS != "windows" {
				// powershell always uses \r\n
			}

			script := buildPwshScript(tc.shell, []string{"echo hello"}, false)

			if tc.wantEOL == "\r\n" && runtime.GOOS == "windows" {
				assert.Contains(t, script, "\r\n")
			}

			if tc.wantEOL == "\n" && runtime.GOOS != "windows" {
				assert.Contains(t, script, "\n")
				// Ensure no stray \r\n (only check lines that aren't empty)
				for _, line := range strings.Split(script, "\n") {
					assert.False(t, strings.HasSuffix(line, "\r"),
						"unexpected \\r in line: %q", line)
				}
			}
		})
	}
}

func TestBuildPwshScript_Shebang(t *testing.T) {
	script := buildPwshScript("pwsh", []string{"echo hello"}, false)

	if runtime.GOOS == "windows" {
		assert.False(t, strings.HasPrefix(script, "#!"),
			"should not have shebang on Windows")
	} else {
		assert.True(t, strings.HasPrefix(script, "#!"),
			"should have shebang on non-Windows")
		assert.Contains(t, script, "pwsh")
	}
}

func TestBuildPwshScript_ErrorCheck(t *testing.T) {
	script := buildPwshScript("pwsh", []string{"echo a", "echo b"}, false)

	assert.Contains(t, script, "if(!$?) { Exit &{if($LASTEXITCODE) {$LASTEXITCODE} else {1}} }")
}

func TestBuildPwshScript_DebugTrace(t *testing.T) {
	with := buildPwshScript("pwsh", []string{"echo a"}, true)
	without := buildPwshScript("pwsh", []string{"echo a"}, false)

	assert.Contains(t, with, "Set-PSDebug -Trace 2")
	assert.NotContains(t, without, "Set-PSDebug -Trace 2")
}

func TestBuildPwshScript_EchoesCommands(t *testing.T) {
	script := buildPwshScript("pwsh", []string{"echo hello"}, false)

	assert.Contains(t, script, "$ echo hello")
}

func TestBuildPwshScript_MultilineCollapsed(t *testing.T) {
	script := buildPwshScript("pwsh", []string{"echo first\necho second"}, false)

	// psQuoteVariable escapes # to `#, so check for the escaped version.
	assert.Contains(t, script, "collapsed multi-line command")
	assert.Contains(t, script, "echo first")
	assert.Contains(t, script, "echo second")
}

func TestBuildPwshScript_PreservesExitCode(t *testing.T) {
	script := buildPwshScript("pwsh", []string{"echo hello"}, false)

	assert.Contains(t, script, "$_runner_exit_code = $LASTEXITCODE")
	assert.Contains(t, script, "$global:LASTEXITCODE = $_runner_exit_code")
}

func TestPsQuoteVariable(t *testing.T) {
	tests := map[string]struct {
		input    string
		expected string
	}{
		"plain string": {
			input:    "hello",
			expected: `"hello"`,
		},
		"with dollar sign": {
			input:    "$foo",
			expected: "\"`$foo\"",
		},
		"with backtick": {
			input:    "foo`bar",
			expected: "\"foo``bar\"",
		},
		"with double quote": {
			input:    `say "hello"`,
			expected: "\"say `\"hello`\"\"",
		},
		"with single quote": {
			input:    "it's",
			expected: "\"it`'s\"",
		},
		"with newline": {
			input:    "line1\nline2",
			expected: "\"line1`nline2\"",
		},
		"with tab": {
			input:    "col1\tcol2",
			expected: "\"col1`tcol2\"",
		},
		"with smart quotes": {
			input:    "\u201cleft\u201d \u201elow\u201c",
			expected: "\"`\u201cleft`\u201d `\u201elow`\u201c\"",
		},
		"with hash": {
			input:    "# comment",
			expected: "\"`# comment\"",
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.expected, psQuoteVariable(tc.input))
		})
	}
}

func TestBuildScript_DispatchBash(t *testing.T) {
	script := Build("bash", []string{"echo hello"}, false, false)
	assert.Contains(t, script, "eval")
	assert.NotContains(t, script, "$ErrorActionPreference")
}

func TestBuildScript_DispatchPwsh(t *testing.T) {
	script := Build("pwsh", []string{"echo hello"}, false, false)
	assert.Contains(t, script, "$ErrorActionPreference")
	assert.NotContains(t, script, "eval")
}

func TestBuildScript_DispatchPowershell(t *testing.T) {
	script := Build("powershell", []string{"echo hello"}, false, false)
	assert.Contains(t, script, "$ErrorActionPreference")
}

func TestBuildScript_DispatchSh(t *testing.T) {
	script := Build("sh", []string{"echo hello"}, false, false)
	assert.Contains(t, script, "eval")
}

func TestBuildBashScript_AllEmptyLines(t *testing.T) {
	script := buildBashScript("bash", []string{"", "", ""}, false, false)
	// Should still produce a valid script with shebang and eval wrapper.
	assert.Contains(t, script, "eval")
	assert.Contains(t, script, "exit 0")
	// Should not contain any "$ " echo prefix for empty lines.
	assert.NotContains(t, script, "$ \n")
}

func TestResolveBash_FindsSomething(t *testing.T) {
	path, err := resolveBash()
	require.NoError(t, err)
	assert.NotEmpty(t, path)
	// Should be an absolute path
	assert.True(t, strings.HasPrefix(path, "/") || strings.Contains(path, ":\\"),
		"expected absolute path, got %s", path)
}

func TestShellPath_Bash(t *testing.T) {
	path, err := shellPath("bash")
	require.NoError(t, err)
	assert.NotEmpty(t, path)
}

func TestShellPath_Sh(t *testing.T) {
	path, err := shellPath("sh")
	require.NoError(t, err)
	assert.NotEmpty(t, path)
}

func TestShellEscape(t *testing.T) {
	tests := map[string]struct {
		input    string
		expected string
	}{
		"empty": {
			input:    "",
			expected: "''",
		},
		"safe string": {
			input:    "hello",
			expected: "hello",
		},
		"with spaces": {
			input:    "hello world",
			expected: `"hello world"`,
		},
		"with dollar": {
			input:    "$HOME",
			expected: `"\$HOME"`,
		},
		"with backtick": {
			input:    "foo`bar",
			expected: `"foo\` + "`" + `bar"`,
		},
		"with double quote": {
			input:    `say "hi"`,
			expected: `"say \"hi\""`,
		},
		"with backslash": {
			input:    `path\to`,
			expected: `"path\\to"`,
		},
		"with special chars": {
			input:    "a & b | c",
			expected: `"a & b | c"`,
		},
		"windows path": {
			input:    `c:\windows`,
			expected: `"c:\\windows"`,
		},
		"parentheses": {
			input:    "x&(y)",
			expected: `"x&(y)"`,
		},
		"single quotes around var": {
			input:    "'$HOME'",
			expected: `"'\$HOME'"`,
		},
		"safe with slashes": {
			input:    "foo/bar/baz",
			expected: "foo/bar/baz",
		},
		"safe with dots": {
			input:    "file.txt",
			expected: "file.txt",
		},
		"safe with hyphens and underscores": {
			input:    "my-file_name",
			expected: "my-file_name",
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.expected, shellEscape(tc.input))
		})
	}
}
