package configfile

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

// derivedSystemIDPrefix marks a system_id as having been derived from the
// on-disk seed plus a configuration fingerprint, as opposed to:
//
//   - "s_" — derived from a stable hardware machine identifier
//   - "r_" — random fallback
//
// Server-side validation (Ci::RunnerManager) only enforces
// `length: { maximum: 64 }` on system_xid, so introducing a new prefix is
// transparent to GitLab. The runner-side regex in system_id_state.go is
// only used to validate the seed file; derived ids are not round-tripped
// through that path.
const derivedSystemIDPrefix = "c_"

// derivedSystemIDLength matches the legacy 12-char suffix length used by
// the s_/r_ prefixes, so the on-the-wire shape stays consistent.
const derivedSystemIDLength = 12

// systemIDFingerprint is the explicit, curated set of RunnerConfig fields
// that participate in the config_hash derivation. The set is deliberately
// narrow:
//
//   - It is restricted to fields that semantically define which runner
//     manager this is, so that two RunnerConfig entries differing only in
//     operational tuning (limit, request_concurrency, output_limit, ...)
//     still collapse onto one Ci::RunnerManager row.
//   - It excludes anything binary-version-derived (Version, Revision,
//     Platform, Architecture) so that an in-place gitlab-runner upgrade
//     does not mint a fresh ci_runner_machines row per host on every
//     release.
//   - It excludes anything probed at runtime (Features, Config.Gpus, IP
//     address) so that a transient probe failure or a server-derived
//     attribute does not flap the id.
//
// New fields should only be added here when they genuinely change the
// runner's identity from a fleet-visibility perspective.
type systemIDFingerprint struct {
	Executor   string             `json:"executor,omitempty"`
	Shell      string             `json:"shell,omitempty"`
	Labels     common.Labels      `json:"labels,omitempty"`
	Autoscaler *autoscalerFP      `json:"autoscaler,omitempty"`
	Machine    *machineFP         `json:"machine,omitempty"`
	Kubernetes *kubernetesFP      `json:"kubernetes,omitempty"`
}

type autoscalerFP struct {
	Plugin       string                       `json:"plugin,omitempty"`
	PluginConfig common.AutoscalerSettingsMap `json:"plugin_config,omitempty"`
}

// machineFP captures the legacy docker+machine identity bits that, in
// practice, encode the target zone/region (e.g. via --amazonec2-region or
// --google-zone in MachineOptions). docker+machine is deprecated for
// removal in GitLab 20.0 but is still in use today, so the prototype
// includes it. MachineOptions are sorted before hashing because their
// declaration order in config.toml is not semantically meaningful.
type machineFP struct {
	MachineDriver  string   `json:"machine_driver,omitempty"`
	MachineOptions []string `json:"machine_options,omitempty"`
}

// kubernetesFP captures the cluster identity bits that meaningfully
// distinguish managers in multi-cluster deployments. Host + Namespace is
// usually sufficient; NodeSelector is included because deployments often
// use it to encode zone (topology.kubernetes.io/zone) or instance class.
type kubernetesFP struct {
	Host         string            `json:"host,omitempty"`
	Namespace    string            `json:"namespace,omitempty"`
	NodeSelector map[string]string `json:"node_selector,omitempty"`
}

// deriveSystemID returns a stable per-RunnerConfig system_id of the form
// "c_<12 hex chars>", computed from the on-disk seed plus the curated
// fingerprint above. Determinism relies on:
//
//   - encoding/json sorting map keys when marshalling map[string]X
//   - struct fields being encoded in declaration order
//   - explicit pre-sort of slice fields whose declaration order is not
//     semantically meaningful (e.g. MachineOptions)
//
// If the seed is empty the function returns "" so the caller can decide
// whether to fail loudly or fall back to static behaviour.
func deriveSystemID(seed string, r *common.RunnerConfig) (string, error) {
	if seed == "" {
		return "", nil
	}
	if r == nil {
		return "", fmt.Errorf("nil runner config")
	}

	fp := buildFingerprint(r)

	// Canonical JSON: encoding/json sorts string-keyed maps and emits
	// struct fields in declaration order, both of which are stable
	// across Go versions per the encoding/json contract.
	payload, err := json.Marshal(fp)
	if err != nil {
		return "", fmt.Errorf("encoding system_id fingerprint: %w", err)
	}

	h := sha256.New()
	_, _ = h.Write([]byte(seed))
	// Domain separator between seed and payload so that
	// (seed="ab", payload="c") and (seed="a", payload="bc") cannot
	// collide.
	_, _ = h.Write([]byte{0})
	_, _ = h.Write(payload)

	sum := h.Sum(nil)
	return derivedSystemIDPrefix + hex.EncodeToString(sum)[:derivedSystemIDLength], nil
}

// resolveRunnerSystemID returns the system_id that should be assigned to
// the given RunnerConfig according to the configured derivation mode.
//
// An empty / unset mode falls back to SystemIDDerivationStatic, preserving
// backwards compatibility with existing config.toml files.
func resolveRunnerSystemID(seed string, r *common.RunnerConfig, mode string) (string, error) {
	switch mode {
	case "", common.SystemIDDerivationStatic:
		return seed, nil
	case common.SystemIDDerivationConfigHash:
		derived, err := deriveSystemID(seed, r)
		if err != nil {
			return "", err
		}
		if derived == "" {
			// Empty seed: fall back to seed (which is also "") so the
			// caller's existing "unknown" handling kicks in instead of
			// silently shipping a content-only hash that ignores host
			// identity.
			return seed, nil
		}
		return derived, nil
	default:
		return "", fmt.Errorf("unknown system_id_derivation %q (valid: %q, %q)",
			mode, common.SystemIDDerivationStatic, common.SystemIDDerivationConfigHash)
	}
}

func buildFingerprint(r *common.RunnerConfig) systemIDFingerprint {
	fp := systemIDFingerprint{
		Executor: r.Executor,
		Shell:    r.Shell,
		Labels:   r.ComputedLabels(),
	}

	if r.Autoscaler != nil {
		fp.Autoscaler = &autoscalerFP{
			Plugin:       r.Autoscaler.Plugin,
			PluginConfig: r.Autoscaler.PluginConfig,
		}
	}

	if r.Machine != nil {
		opts := append([]string(nil), r.Machine.MachineOptions...)
		sort.Strings(opts)
		fp.Machine = &machineFP{
			MachineDriver:  r.Machine.MachineDriver,
			MachineOptions: opts,
		}
	}

	if r.Kubernetes != nil {
		fp.Kubernetes = &kubernetesFP{
			Host:         r.Kubernetes.Host,
			Namespace:    r.Kubernetes.Namespace,
			NodeSelector: r.Kubernetes.NodeSelector,
		}
	}

	return fp
}
