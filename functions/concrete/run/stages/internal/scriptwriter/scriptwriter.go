package scriptwriter

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

var bashFallbackPaths = []string{
	"/usr/local/bin/bash",
	"/usr/bin/bash",
	"/bin/bash",
	"/usr/local/bin/sh",
	"/usr/bin/sh",
	"/bin/sh",
	"/busybox/sh",
}

// resolveBash finds the first available bash/sh binary on the system.
// It checks PATH first, then falls back to known absolute paths.
func resolveBash() (string, error) {
	for _, name := range []string{"bash", "sh"} {
		if p, err := exec.LookPath(name); err == nil {
			return p, nil
		}
	}

	for _, p := range bashFallbackPaths {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, nil
		}
	}

	return "", fmt.Errorf("shell not found")
}

// shellPath returns the resolved path for the given shell name.
func shellPath(name string) (string, error) {
	switch name {
	case "pwsh", "powershell":
		return exec.LookPath(name)
	default:
		return resolveBash()
	}
}

// build takes raw script lines and wraps them in a complete shell
// script with appropriate error handling and shell options.
func Build(shell string, lines []string, exitCodeCheck bool, debugTrace bool) string {
	switch shell {
	case "pwsh", "powershell":
		return buildPwshScript(shell, lines, debugTrace)
	default:
		return buildBashScript(shell, lines, exitCodeCheck, debugTrace)
	}
}

func buildBashScript(shell string, lines []string, exitCodeCheck bool, debugTrace bool) string {
	shPath, err := shellPath(shell)
	if err != nil {
		shPath = "/bin/sh"
	}

	checkErr := ""
	if exitCodeCheck {
		checkErr = "\n_runner_exit_code=$?; if [ $_runner_exit_code -ne 0 ]; then exit $_runner_exit_code; fi"
	}

	var body strings.Builder
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			body.WriteString("\n")
			continue
		}

		// Save exit code, echo the command, restore exit code,
		// then execute. This way $? from the previous command
		// is preserved if the user's script references it.
		body.WriteString("_runner_exit_code=$?\n")

		// Multi-line commands get a collapsed display, showing
		// only the first line with a "collapsed" hint.
		if nlIdx := strings.Index(line, "\n"); nlIdx != -1 {
			body.WriteString("echo " + shellEscape("\033[32;1m$ "+line[:nlIdx]+" # collapsed multi-line command\033[0m") + "\n")
		} else {
			body.WriteString("echo " + shellEscape("\033[32;1m$ "+line+"\033[0m") + "\n")
		}

		body.WriteString("(exit $_runner_exit_code)\n")
		body.WriteString(line + checkErr + "\n")
	}

	var buf strings.Builder
	buf.WriteString("#!" + shPath + "\n\n")
	buf.WriteString("trap exit 1 TERM\n\n")
	if debugTrace {
		buf.WriteString("set -o xtrace\n")
	}
	buf.WriteString("if set -o | grep pipefail > /dev/null; then set -o pipefail; fi; set -o errexit\n")
	buf.WriteString("set +o noclobber\n")
	buf.WriteString(": | (eval " + shellEscape(body.String()) + ")\n")
	buf.WriteString("exit 0\n")

	return buf.String()
}

func buildPwshScript(shell string, lines []string, debugTrace bool) string {
	shPath, err := shellPath(shell)
	if err != nil {
		shPath = shell
	}

	eol := "\r\n"
	if runtime.GOOS != "windows" {
		eol = "\n"
	}

	checkErr := eol + "if(!$?) { Exit &{if($LASTEXITCODE) {$LASTEXITCODE} else {1}} }" + eol

	var body strings.Builder
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			body.WriteString(eol)
			continue
		}

		// Save exit code, echo the command, restore exit code,
		// then execute.
		body.WriteString("$_runner_exit_code = $LASTEXITCODE" + eol)

		// Multi-line commands get a collapsed display.
		displayLine := line
		if nlIdx := strings.Index(line, "\n"); nlIdx != -1 {
			displayLine = line[:nlIdx] + " # collapsed multi-line command"
		}
		body.WriteString("echo " + psQuoteVariable("\033[32;1m$ "+displayLine+"\033[0m") + eol)

		body.WriteString("$global:LASTEXITCODE = $_runner_exit_code" + eol)
		body.WriteString(line + checkErr)
	}

	var buf strings.Builder

	if runtime.GOOS != "windows" {
		buf.WriteString("#!" + shPath + eol)
	}

	buf.WriteString("& {" + eol + eol)
	if debugTrace {
		buf.WriteString("Set-PSDebug -Trace 2" + eol)
	}
	buf.WriteString(`$ErrorActionPreference = "Stop"` + eol)
	buf.WriteString(body.String() + eol)
	buf.WriteString("}" + eol + eol)

	return buf.String()
}

// psReplacer escapes special characters for PowerShell double-quoted strings.
var psReplacer = strings.NewReplacer(
	"`", "``",
	"\a", "`a",
	"\b", "`b",
	"\f", "`f",
	"\r", "`r",
	"\n", "`n",
	"\t", "`t",
	"\v", "`v",
	"#", "`#",
	"'", "`'",
	`"`, "`\"",
	"$", "`$",
	"\u201c", "`\u201c",
	"\u201d", "`\u201d",
	"\u201e", "`\u201e",
)

// psQuoteVariable escapes a string for use in a PowerShell double-quoted context,
// preventing variable expansion and special character interpretation.
func psQuoteVariable(text string) string {
	return `"` + psReplacer.Replace(text) + `"`
}

// shellEscape double-quotes a string, escaping only the characters that
// are special inside POSIX double quotes.
func shellEscape(input string) string {
	if input == "" {
		return "''"
	}

	var sb strings.Builder
	sb.Grow(len(input) * 2)

	needsQuoting := false
	for _, c := range []byte(input) {
		switch c {
		case '`':
			sb.WriteString("\\`")
			needsQuoting = true
		case '"':
			sb.WriteString(`\"`)
			needsQuoting = true
		case '\\':
			sb.WriteString(`\\`)
			needsQuoting = true
		case '$':
			sb.WriteString(`\$`)
			needsQuoting = true
		case ' ', '!', '#', '%', '&', '(', ')', '*', '<', '=', '>', '?', '[', '|':
			sb.WriteByte(c)
			needsQuoting = true
		default:
			sb.WriteByte(c)
		}
	}

	if needsQuoting {
		return `"` + sb.String() + `"`
	}

	return sb.String()
}
