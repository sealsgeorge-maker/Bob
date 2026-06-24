// Package vaulterr maps Vault error classifications (helpers/vault.Fault) to
// the job failure reasons used by common.BuildError. It exists so the two
// Vault-backed secret resolvers (vault, gitlab_secrets_manager) share a single
// mapping instead of duplicating it.
//
// The HTTP-status-code classification itself lives in helpers/vault
// (vault.ClassifyError); this package only translates the resulting Fault into
// a *common.BuildError. The split is required because helpers/vault cannot
// import common without creating an import cycle.
package vaulterr

import (
	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/vault"
)

// Classify wraps a Vault error in a *common.BuildError with the appropriate
// failure reason:
//
//   - vault.FaultUser   -> ConfigurationError              (mapped to ScriptFailure)
//   - vault.FaultServer -> RunnerExternalDependencyFailure (mapped to RunnerSystemFailure)
//   - vault.FaultNone   -> the original error, unchanged (treated as a runner
//     system failure by the build layer)
//
// See https://gitlab.com/gitlab-com/gl-infra/production-engineering/-/work_items/28729
func Classify(err error) error {
	if err == nil {
		return nil
	}

	switch vault.ClassifyError(err) {
	case vault.FaultUser:
		return &common.BuildError{
			Inner:         err,
			FailureReason: common.ConfigurationError,
		}
	case vault.FaultServer:
		return &common.BuildError{
			Inner:         err,
			FailureReason: common.RunnerExternalDependencyFailure,
		}
	default:
		return err
	}
}
