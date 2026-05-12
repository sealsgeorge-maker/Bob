//go:build !integration

package commands

import (
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

func newRunnerForTracker(name, token string, from ...string) *common.RunnerConfig {
	rc := &common.RunnerConfig{
		Name: name,
		RunnerCredentials: common.RunnerCredentials{
			Token: token,
			URL:   "https://gitlab.example.com/",
		},
	}
	if len(from) > 0 {
		rc.Spillover = &common.RunnerSpilloverConfig{From: from}
	}
	return rc
}

func TestSaturationTracker_GateOpenWhenNoSpilloverConfigured(t *testing.T) {
	tr := newSaturationTracker()
	r := newRunnerForTracker("primary", "tok-primary")

	assert.True(t, tr.isGateOpen(r),
		"runner without spillover config should always be allowed to poll")
}

func TestSaturationTracker_GateClosedUntilEveryPrimarySaturated(t *testing.T) {
	tr := newSaturationTracker()
	primaryA := newRunnerForTracker("primary-a", "tok-a")
	primaryB := newRunnerForTracker("primary-b", "tok-b")
	secondary := newRunnerForTracker("secondary", "tok-s", "primary-a", "primary-b")

	// No primaries saturated yet → gate closed.
	assert.False(t, tr.isGateOpen(secondary))

	// One primary saturated is not enough.
	tr.markSaturated(primaryA)
	assert.False(t, tr.isGateOpen(secondary),
		"gate must remain closed while at least one primary still has capacity")

	// All primaries saturated → gate opens.
	tr.markSaturated(primaryB)
	assert.True(t, tr.isGateOpen(secondary))

	// Primary A regaining capacity closes the gate again.
	tr.markAvailable(primaryA)
	assert.False(t, tr.isGateOpen(secondary),
		"a single primary recovering must immediately re-close the gate")
}

func TestSaturationTracker_HoldWindowExpires(t *testing.T) {
	tr := newSaturationTracker()
	primary := newRunnerForTracker("primary", "tok-p")
	secondary := newRunnerForTracker("secondary", "tok-s", "primary")
	secondary.Spillover.Hold = 50 * time.Millisecond

	tr.markSaturated(primary)
	assert.True(t, tr.isGateOpen(secondary), "gate opens immediately on saturation")

	time.Sleep(80 * time.Millisecond)

	assert.False(t, tr.isGateOpen(secondary),
		"once hold elapses with no fresh saturation, gate must close again")
}

func TestSaturationTracker_DefaultHoldApplied(t *testing.T) {
	tr := newSaturationTracker()
	primary := newRunnerForTracker("primary", "tok-p")
	secondary := newRunnerForTracker("secondary", "tok-s", "primary")
	// secondary.Spillover.Hold left at zero → should fall back to 30s default.

	tr.markSaturated(primary)
	assert.True(t, tr.isGateOpen(secondary))
	// A short sleep should not be enough to elapse the 30s default.
	time.Sleep(20 * time.Millisecond)
	assert.True(t, tr.isGateOpen(secondary),
		"default hold (30s) must not expire after 20ms")
}

func TestSaturationTracker_UnknownPrimaryConservativelyClosesGate(t *testing.T) {
	// Validate() rejects unknown names at config-load, but a hot reload
	// could leave a stale reference. We must not spill prematurely.
	tr := newSaturationTracker()
	secondary := newRunnerForTracker("secondary", "tok-s", "ghost-runner")

	assert.False(t, tr.isGateOpen(secondary),
		"unknown primary should be treated as not-saturated, keeping the gate closed")
}

func TestSaturationTracker_SpilloverEventCounter(t *testing.T) {
	tr := newSaturationTracker()
	primary := newRunnerForTracker("primary", "tok-p")
	secondary := newRunnerForTracker("secondary", "tok-s", "primary")

	// Primary picking up a job should NOT increment the spillover counter.
	tr.recordSpilloverPickup(primary)

	// Secondary picking up a job (only happens when gate was open, i.e.
	// primary was saturated) should increment.
	tr.recordSpilloverPickup(secondary)
	tr.recordSpilloverPickup(secondary)

	got := testutil.ToFloat64(tr.spilloverEvents.WithLabelValues(
		secondary.ShortDescription(), secondary.Name, secondary.GetSystemID()))
	assert.Equal(t, float64(2), got)

	// Primary has no spillover config → no label series should be created for it.
	collected := testutil.CollectAndCount(tr.spilloverEvents)
	assert.Equal(t, 1, collected,
		"only the spillover-gated runner should appear in the events counter")
}

func TestSaturationTracker_MarkOperationsAreNoOpForUnnamedRunner(t *testing.T) {
	tr := newSaturationTracker()
	unnamed := newRunnerForTracker("", "tok-x")

	// Must not panic and must not store anything under the empty key.
	tr.markSaturated(unnamed)
	tr.markAvailable(unnamed)

	assert.False(t, tr.isSaturated("", time.Hour),
		"empty-name runner must not pollute the tracker")
}

func TestSaturationTracker_PrometheusCollectorContractIsHonored(t *testing.T) {
	// The tracker is registered as a prometheus.Collector in serveMetrics.
	// A minimal smoke test ensures Describe/Collect don't deadlock under the
	// internal mutex and emit the two metric families we expect.
	tr := newSaturationTracker()
	primary := newRunnerForTracker("primary", "tok-p")
	tr.markSaturated(primary)
	tr.markAvailable(primary)

	reg := prometheus.NewPedanticRegistry()
	reg.MustRegister(&tr)
	mfs, err := reg.Gather()
	assert.NoError(t, err)

	names := make(map[string]bool, len(mfs))
	for _, mf := range mfs {
		names[mf.GetName()] = true
	}
	assert.True(t, names["gitlab_runner_saturated"])
	// spillover_events_total has no series yet (no spillover pickups recorded)
	// so prometheus may omit it from gather output; that's expected behaviour.
}
