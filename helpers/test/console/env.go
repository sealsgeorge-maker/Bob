// Package console provides test helpers that force a known initial console
// codepage for a subtest, so the PowerShell encoding tests (executors/shell
// integration test, functions/concrete step test) can reproduce non-UTF-8
// codepage regressions regardless of the host default. Windows-only; on
// other platforms the helpers compile to no-ops.
package console

import "os"

// envForceInitialCP carries the codepage the child must apply, and its
// presence is also what tells the helper it IS the child. The two roles are
// deliberately one: a re-exec only exists to hand the subtest its own console
// at a known codepage, so "you are the child" and "here is the codepage"
// always travel together.
//
// It follows that setting it by hand, rather than letting the helper set it,
// does two things at once:
//   - ReExecWithInitialConsoleCP skips the re-exec, so the subtest runs
//     inline (useful to compare an inline run against a re-execed one);
//   - ApplyHelperCPIfChild then applies the value to the console you are
//     already in, so it must be a real codepage (1252, 65001, ...). A
//     flag-like "1" is not one, and SetConsoleOutputCP rejects it.
const envForceInitialCP = "GITLAB_RUNNER_TEST_FORCE_INITIAL_CP"

// IsReExecChild reports whether envForceInitialCP is set, i.e. whether this
// process is the re-exec child (or is being made to behave like one; see the
// const). Lets TestMain implementations skip per-process setup (like
// rebuilding a test binary) that the child can reuse from the parent.
func IsReExecChild() bool {
	return os.Getenv(envForceInitialCP) != ""
}
