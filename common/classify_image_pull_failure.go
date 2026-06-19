package common

import (
	"strings"

	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
)

// ClassifyImagePullFailure inspects an error or status message from an image
// pull (Docker daemon, Kubernetes container waiting reason, etc.) and returns
// the most specific failure reason possible.
//
//   - Network-level failures (DNS, TCP, TLS, I/O timeout) → RunnerExternalDependencyFailure
//   - Image or tag does not exist → ConfigurationError
//   - Access denied to a private image (missing/insufficient credentials,
//     wrong image path) → ConfigurationError
//   - Everything else (ambiguous auth, e.g. "unauthorized: authentication
//     required", which can be a transient registry-side hiccup) → ImagePullFailure
func ClassifyImagePullFailure(msg string) spec.JobFailureReason {
	lower := strings.ToLower(msg)

	switch {
	case strings.Contains(lower, "dial tcp"),
		strings.Contains(lower, "connection refused"),
		strings.Contains(lower, "no such host"),
		strings.Contains(lower, "i/o timeout"),
		strings.Contains(lower, "tls handshake"):
		return RunnerExternalDependencyFailure

	case strings.Contains(lower, "not found"),
		strings.Contains(lower, "manifest unknown"):
		return ConfigurationError

	// Access-denied errors are user/config problems: the image is private and
	// the job either provided no credentials, provided ones without access, or
	// referenced a wrong image path. These are distinct from a bare
	// "unauthorized: authentication required", which is left as ImagePullFailure
	// because it can also be a transient registry-side authentication hiccup.
	case strings.Contains(lower, "pull access denied"),
		strings.Contains(lower, "access to the resource is denied"),
		strings.Contains(lower, "no basic auth credentials"),
		strings.Contains(lower, "repository does not exist or may require"):
		return ConfigurationError

	default:
		return ImagePullFailure
	}
}
