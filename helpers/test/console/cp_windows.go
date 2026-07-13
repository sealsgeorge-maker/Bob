//go:build windows

package console

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"
)

// ReExecWithInitialConsoleCP re-execs the current test binary with
// CREATE_NEW_CONSOLE and a hidden window, giving the child its own console
// set to codepage cp before any test logic runs (see ApplyHelperCPIfChild).
// It is a no-op returning false in any process where envForceInitialCP is
// already set, so the caller runs the body inline: that is how the child
// proceeds, and also how an inline run can be forced from the outside (see
// the const's doc). In the parent it runs the child and forwards its output
// and outcome onto t so the re-exec is invisible: the subtest's log output,
// indentation, pass/fail/skip status and exit code read exactly as if the
// test had run inline (only wall-clock time differs). It returns true in the
// parent so the caller returns without running the body a second time.
//
// Typical usage:
//
//	if console.ReExecWithInitialConsoleCP(t, 1252) {
//	    return
//	}
//	console.ApplyHelperCPIfChild(t)
//
// The env-var sentinel re-exec mirrors the Go stdlib's own "fork"-like
// test isolation idiom (GO_EXEC_TEST_PID, see
// https://cs.opensource.google/go/go/+/refs/tags/go1.26.2:src/os/exec/exec_test.go;l=78).
func ReExecWithInitialConsoleCP(t *testing.T, cp uint32) (reExeced bool) {
	if os.Getenv(envForceInitialCP) != "" {
		// Already in the child.
		return false
	}

	// Build the child argv from scratch: a -test.run pinning this exact
	// subtest, plus -test.v so the child always emits the go-test frame that
	// forwardChildOutput parses, independent of the parent's verbosity.
	// Inherited parent flags would multiply CI cost (-test.count), collide
	// between parent and child (-coverprofile), or bypass the re-execed
	// subtest (-test.skip).
	//
	// Splitting on "/" then QuoteMeta-escaping each segment relies on go
	// test having already replaced whitespace in t.Name() with '_'
	// (testing.rewrite in src/testing/match.go); undocumented in
	// `go doc testing`, hence recorded here.
	parts := strings.Split(t.Name(), "/")
	for i, p := range parts {
		parts[i] = "^" + regexp.QuoteMeta(p) + "$"
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0],
		"-test.run="+strings.Join(parts, "/"), "-test.v")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_CONSOLE,
		HideWindow:    true,
	}
	cmd.Env = append(os.Environ(), fmt.Sprintf("%s=%d", envForceInitialCP, cp))
	// WaitDelay bounds the output drain after t.Context cancellation so a
	// hung child cannot block the test forever.
	cmd.WaitDelay = 10 * time.Second

	out, err := cmd.CombinedOutput()
	forwardChildOutput(t, out, err)
	return true
}

// reFrame matches the go-test frame lines the child prints around the actual
// test body (RUN/PAUSE/CONT headers, the --- PASS/FAIL/SKIP results, and the
// final PASS/FAIL verdict). forwardChildOutput drops them so only the body,
// which an inline run would also have produced, is re-surfaced.
var reFrame = regexp.MustCompile(`^\s*(=== (RUN|PAUSE|CONT|NAME)\b|--- (PASS|FAIL|SKIP):|PASS$|FAIL$|ok\s|FAIL\s)`)

// forwardChildOutput reproduces the re-execed child's output and outcome on t
// as if the subtest had run inline. The child's body is re-emitted through
// t.Output() rather than a raw os.Stdout write or t.Logf wrapper: t.Output()
// attributes the text to this subtest with the right buffering (hidden on a
// non-verbose pass, shown under --- FAIL / in -v) and indentation, and adds
// no file:line prefix, so the result is byte-identical to an inline t.Log.
// The subtest's own result line gives both the outcome and the indent width
// to strip before t.Output() re-indents at the parent subtest's depth.
func forwardChildOutput(t *testing.T, out []byte, runErr error) {
	resultRe := regexp.MustCompile(
		`^(\s*)--- (PASS|FAIL|SKIP): ` + regexp.QuoteMeta(t.Name()) + ` \(`)

	var outcome string
	var baseIndent int
	var body []string
	for _, raw := range strings.Split(string(out), "\n") {
		line := strings.TrimRight(raw, "\r")
		if m := resultRe.FindStringSubmatch(line); m != nil {
			outcome, baseIndent = m[2], len(m[1])
			continue
		}
		if reFrame.MatchString(line) {
			continue
		}
		body = append(body, line)
	}
	for len(body) > 0 && body[len(body)-1] == "" {
		body = body[:len(body)-1]
	}

	w := t.Output()
	for _, line := range body {
		if leadingSpaces(line) < baseIndent && strings.TrimSpace(line) != "" {
			// Lines the child left below the subtest indent are not
			// go-test-attributed (e.g. logrus writing straight to stderr);
			// an inline run keeps them at column 0. Forward them to the
			// parent's stderr, which go test captures the same way, rather
			// than through t.Output() which would indent them.
			fmt.Fprintln(os.Stderr, line)
		} else {
			fmt.Fprintln(w, dedent(line, baseIndent))
		}
	}

	switch outcome {
	case "FAIL":
		t.Fail()
	case "SKIP":
		t.SkipNow()
	case "PASS":
		// parent passes
	default:
		// No result line for this subtest: either it crashed (panic; the
		// body already carries the trace) or the re-exec never ran it.
		if runErr != nil {
			t.Fail()
		} else {
			t.Fatalf("re-exec did not run %s", t.Name())
		}
	}
}

// dedent removes up to n leading spaces, preserving any deeper (relative)
// indentation such as testify's multi-line error alignment.
func dedent(s string, n int) string {
	i := 0
	for i < n && i < len(s) && s[i] == ' ' {
		i++
	}
	return s[i:]
}

// leadingSpaces counts the leading ASCII spaces of s.
func leadingSpaces(s string) int {
	i := 0
	for i < len(s) && s[i] == ' ' {
		i++
	}
	return i
}

// ApplyHelperCPIfChild sets the codepage named by envForceInitialCP on the
// console of the current process; no-op when the var is unset (the parent).
// The re-exec child calls it first, so every shell the test spawns inherits
// the codepage. The console it changes is the child's own hidden one when the
// helper set the var, but your terminal if you set it by hand.
func ApplyHelperCPIfChild(t *testing.T) {
	v := os.Getenv(envForceInitialCP)
	if v == "" {
		return
	}
	cp, err := strconv.Atoi(v)
	require.NoError(t, err, "parse %s", envForceInitialCP)
	require.NoError(t, windows.SetConsoleOutputCP(uint32(cp)))
	require.NoError(t, windows.SetConsoleCP(uint32(cp)))
}
