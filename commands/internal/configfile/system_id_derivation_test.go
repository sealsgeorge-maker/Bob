//go:build !integration

package configfile

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

const derivedSystemIDPattern = `^c_[0-9a-f]{12}$`

// runnerWithLabels returns a freshly-built RunnerConfig with the given
// executor and labels post-merged through ComputeLabels (matching the
// state in which configfile.Load() invokes the derivation).
func runnerWithLabels(t *testing.T, executor string, labels common.Labels) *common.RunnerConfig {
	t.Helper()
	r := &common.RunnerConfig{}
	r.Executor = executor
	r.Labels = labels
	r.RunnerSettings.ComputeLabels(nil)
	return r
}

func TestDeriveSystemID_FormatAndPrefix(t *testing.T) {
	r := runnerWithLabels(t, "shell", nil)

	id, err := deriveSystemID("s_abcdef012345", r)
	require.NoError(t, err)
	assert.Regexp(t, regexp.MustCompile(derivedSystemIDPattern), id)
}

func TestDeriveSystemID_EmptySeedReturnsEmpty(t *testing.T) {
	// An empty seed indicates the systemIDState bootstrap failed; the
	// derivation is not authoritative on host identity in that case and
	// must not paper over it with a content-only hash.
	r := runnerWithLabels(t, "shell", nil)

	id, err := deriveSystemID("", r)
	require.NoError(t, err)
	assert.Empty(t, id)
}

func TestDeriveSystemID_NilRunner(t *testing.T) {
	_, err := deriveSystemID("s_abcdef012345", nil)
	assert.Error(t, err)
}

func TestDeriveSystemID_DeterministicAcrossInvocations(t *testing.T) {
	r := runnerWithLabels(t, "docker-autoscaler", common.Labels{
		"zone":    "us-east-1a",
		"cluster": "prod",
	})

	id1, err := deriveSystemID("s_abcdef012345", r)
	require.NoError(t, err)
	id2, err := deriveSystemID("s_abcdef012345", r)
	require.NoError(t, err)
	assert.Equal(t, id1, id2,
		"derivation must be deterministic for identical (seed, config)")
}

func TestDeriveSystemID_MapKeyOrderIndependent(t *testing.T) {
	// Go's map iteration order is randomized; this test catches any
	// accidental reliance on iteration order in the canonical encoding.
	a := runnerWithLabels(t, "docker-autoscaler", common.Labels{
		"zone":    "us-east-1a",
		"cluster": "prod",
		"team":    "ci",
	})
	b := runnerWithLabels(t, "docker-autoscaler", common.Labels{
		"team":    "ci",
		"zone":    "us-east-1a",
		"cluster": "prod",
	})

	idA, err := deriveSystemID("s_abcdef012345", a)
	require.NoError(t, err)
	idB, err := deriveSystemID("s_abcdef012345", b)
	require.NoError(t, err)
	assert.Equal(t, idA, idB,
		"label maps with the same key/value pairs must hash identically")
}

func TestDeriveSystemID_DifferentSeedsDiffer(t *testing.T) {
	r := runnerWithLabels(t, "shell", nil)

	a, err := deriveSystemID("s_aaaaaaaaaaaa", r)
	require.NoError(t, err)
	b, err := deriveSystemID("s_bbbbbbbbbbbb", r)
	require.NoError(t, err)
	assert.NotEqual(t, a, b,
		"different seeds with identical config must produce different ids")
}

func TestDeriveSystemID_FingerprintInputsAreSensitive(t *testing.T) {
	const seed = "s_abcdef012345"

	base := runnerWithLabels(t, "docker-autoscaler", common.Labels{"zone": "us-east-1a"})
	baseID, err := deriveSystemID(seed, base)
	require.NoError(t, err)

	tests := map[string]func() *common.RunnerConfig{
		"executor differs": func() *common.RunnerConfig {
			return runnerWithLabels(t, "shell", common.Labels{"zone": "us-east-1a"})
		},
		"shell differs": func() *common.RunnerConfig {
			r := runnerWithLabels(t, "docker-autoscaler", common.Labels{"zone": "us-east-1a"})
			r.Shell = "pwsh"
			return r
		},
		"label value differs": func() *common.RunnerConfig {
			return runnerWithLabels(t, "docker-autoscaler", common.Labels{"zone": "us-east-1b"})
		},
		"autoscaler plugin differs": func() *common.RunnerConfig {
			r := runnerWithLabels(t, "docker-autoscaler", common.Labels{"zone": "us-east-1a"})
			r.Autoscaler = &common.AutoscalerConfig{Plugin: "fleeting-plugin-aws"}
			return r
		},
		"autoscaler plugin_config differs": func() *common.RunnerConfig {
			r := runnerWithLabels(t, "docker-autoscaler", common.Labels{"zone": "us-east-1a"})
			r.Autoscaler = &common.AutoscalerConfig{
				Plugin: "fleeting-plugin-aws",
				PluginConfig: common.AutoscalerSettingsMap{
					"region": "us-east-1",
				},
			}
			return r
		},
		"k8s host differs": func() *common.RunnerConfig {
			r := runnerWithLabels(t, "kubernetes", common.Labels{"zone": "us-east-1a"})
			r.Kubernetes = &common.KubernetesConfig{Host: "https://api.cluster.example"}
			return r
		},
		"machine driver differs": func() *common.RunnerConfig {
			r := runnerWithLabels(t, "docker+machine", common.Labels{"zone": "us-east-1a"})
			r.Machine = &common.DockerMachine{MachineDriver: "amazonec2"}
			return r
		},
	}

	for name, build := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := deriveSystemID(seed, build())
			require.NoError(t, err)
			assert.NotEqual(t, baseID, got,
				"changing %s must produce a different system_id", name)
		})
	}
}

func TestDeriveSystemID_FingerprintInputsAreInsensitive(t *testing.T) {
	// These fields are explicitly excluded from the fingerprint because
	// they are operational tuning, not identity. Changes to them must
	// not churn ci_runner_machines rows on the GitLab side.
	const seed = "s_abcdef012345"

	base := runnerWithLabels(t, "docker-autoscaler", common.Labels{"zone": "us-east-1a"})
	baseID, err := deriveSystemID(seed, base)
	require.NoError(t, err)

	tests := map[string]func() *common.RunnerConfig{
		"limit differs": func() *common.RunnerConfig {
			r := runnerWithLabels(t, "docker-autoscaler", common.Labels{"zone": "us-east-1a"})
			r.Limit = 50
			return r
		},
		"request_concurrency differs": func() *common.RunnerConfig {
			r := runnerWithLabels(t, "docker-autoscaler", common.Labels{"zone": "us-east-1a"})
			r.RequestConcurrency = 4
			return r
		},
		"output_limit differs": func() *common.RunnerConfig {
			r := runnerWithLabels(t, "docker-autoscaler", common.Labels{"zone": "us-east-1a"})
			r.OutputLimit = 8192
			return r
		},
		"name differs": func() *common.RunnerConfig {
			r := runnerWithLabels(t, "docker-autoscaler", common.Labels{"zone": "us-east-1a"})
			r.Name = "alternate-display-name"
			return r
		},
	}

	for name, build := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := deriveSystemID(seed, build())
			require.NoError(t, err)
			assert.Equal(t, baseID, got,
				"changing %s must NOT change the system_id (operational tuning, not identity)",
				name)
		})
	}
}

func TestDeriveSystemID_MachineOptionsOrderIndependent(t *testing.T) {
	// MachineOptions order is not semantically meaningful (drivers
	// merge the option list as a set), so two configs that differ only
	// in option ordering must hash identically.
	const seed = "s_abcdef012345"

	a := runnerWithLabels(t, "docker+machine", nil)
	a.Machine = &common.DockerMachine{
		MachineDriver: "amazonec2",
		MachineOptions: []string{
			"amazonec2-region=us-east-1",
			"amazonec2-zone=a",
			"amazonec2-instance-type=m5.large",
		},
	}
	b := runnerWithLabels(t, "docker+machine", nil)
	b.Machine = &common.DockerMachine{
		MachineDriver: "amazonec2",
		MachineOptions: []string{
			"amazonec2-instance-type=m5.large",
			"amazonec2-region=us-east-1",
			"amazonec2-zone=a",
		},
	}

	idA, err := deriveSystemID(seed, a)
	require.NoError(t, err)
	idB, err := deriveSystemID(seed, b)
	require.NoError(t, err)
	assert.Equal(t, idA, idB)
}

func TestResolveRunnerSystemID_StaticMode(t *testing.T) {
	r := runnerWithLabels(t, "shell", nil)

	// Empty / "static" / explicit static all preserve the seed.
	for _, mode := range []string{"", common.SystemIDDerivationStatic} {
		got, err := resolveRunnerSystemID("s_abcdef012345", r, mode)
		require.NoError(t, err, "mode=%q", mode)
		assert.Equal(t, "s_abcdef012345", got, "mode=%q", mode)
	}
}

func TestResolveRunnerSystemID_ConfigHashMode(t *testing.T) {
	r := runnerWithLabels(t, "shell", nil)

	got, err := resolveRunnerSystemID("s_abcdef012345", r, common.SystemIDDerivationConfigHash)
	require.NoError(t, err)
	assert.Regexp(t, regexp.MustCompile(derivedSystemIDPattern), got)
}

func TestResolveRunnerSystemID_UnknownMode(t *testing.T) {
	r := runnerWithLabels(t, "shell", nil)

	_, err := resolveRunnerSystemID("s_abcdef012345", r, "fingerprint")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown system_id_derivation")
}

func TestResolveRunnerSystemID_ConfigHashWithEmptySeedFallsBackToSeed(t *testing.T) {
	// If the seed is empty (systemIDState bootstrap failed), the caller
	// will end up with an "unknown" system_id, which is the correct
	// loud-failure mode. Derivation must not silently produce a
	// host-independent id in that case.
	r := runnerWithLabels(t, "shell", nil)

	got, err := resolveRunnerSystemID("", r, common.SystemIDDerivationConfigHash)
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestResolveRunnerSystemID_DistinguishesZonalSiblings(t *testing.T) {
	// The motivating use case: two [[runners]] entries on one host
	// (shared on-disk seed) sharing the same auth token but targeting
	// different zones via autoscaler plugin_config must produce
	// distinct system_ids so they map to distinct Ci::RunnerManager
	// rows server-side.
	const seed = "s_abcdef012345"

	zoneA := runnerWithLabels(t, "docker-autoscaler", nil)
	zoneA.Autoscaler = &common.AutoscalerConfig{
		Plugin:       "fleeting-plugin-aws",
		PluginConfig: common.AutoscalerSettingsMap{"region": "us-east-1", "zone": "us-east-1a"},
	}
	zoneB := runnerWithLabels(t, "docker-autoscaler", nil)
	zoneB.Autoscaler = &common.AutoscalerConfig{
		Plugin:       "fleeting-plugin-aws",
		PluginConfig: common.AutoscalerSettingsMap{"region": "us-east-1", "zone": "us-east-1b"},
	}

	idA, err := resolveRunnerSystemID(seed, zoneA, common.SystemIDDerivationConfigHash)
	require.NoError(t, err)
	idB, err := resolveRunnerSystemID(seed, zoneB, common.SystemIDDerivationConfigHash)
	require.NoError(t, err)
	assert.NotEqual(t, idA, idB)
}
