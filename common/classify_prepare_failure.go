package common

import (
	"strings"

	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
)

// classifyPrepareEnvironmentFailure inspects a prepare-environment error
// message and returns the most specific failure reason possible.
//
//   - Failures caused by the job's own environment (a malformed environment
//     variable exported by the user's shell profile, etc.) → ConfigurationError
//   - Everything else → RunnerSystemFailure
//
// The default is RunnerSystemFailure so that genuine runner/system failures in
// the prepare stage (an unreachable Docker daemon, executor provisioning
// failures, etc.) keep their previous classification and are not swept out of
// the runner's infra SLI.
func classifyPrepareEnvironmentFailure(msg string) spec.JobFailureReason {
	lower := strings.ToLower(msg)

	switch {
	// The Docker daemon rejects a container whose environment contains a
	// malformed variable, e.g. `invalid environment variable: =/builds/...`.
	// This originates from a variable exported by the user's shell profile, so
	// it is a user-configuration problem, not a runner failure.
	case strings.Contains(lower, "invalid environment variable"):
		return ConfigurationError

	default:
		return RunnerSystemFailure
	}
}
