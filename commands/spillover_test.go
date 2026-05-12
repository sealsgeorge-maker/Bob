//go:build !integration

package commands

import (
	"io"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/commands/internal/configfile"
	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	"gitlab.com/gitlab-org/gitlab-runner/executors"
)

// Spillover wiring tests. The saturation_tracker_test.go file exercises the
// tracker in isolation; the tests here pin down that processRunner and
// feedRunner actually drive the tracker at the right moments. A regression
// where someone moves markSaturated / markAvailable out of the right branch
// would pass every unit test but silently break spillover, so these tests
// guard the wiring specifically.

const spilloverTestExecutor = "spillover-test-executor"

func spilloverRunnerCfg(name string, from ...string) *common.RunnerConfig {
	cfg := &common.RunnerConfig{
		Name:               name,
		Limit:              1, // small so the limit-hit test can saturate easily
		RequestConcurrency: 10,
		RunnerCredentials: common.RunnerCredentials{
			Token: "tok-" + name,
			URL:   "https://gitlab.example.com/",
		},
		RunnerSettings: common.RunnerSettings{
			Executor: spilloverTestExecutor,
		},
	}
	if len(from) > 0 {
		cfg.Spillover = &common.RunnerSpilloverConfig{From: from}
	}
	return cfg
}

// newSpilloverTestCommand builds a minimal RunCommand wired to the given
// executor provider. Tests where processRunner reaches Acquire need provider
// mocks; tests that only exercise acquireBuild can ignore the provider.
func newSpilloverTestCommand(t *testing.T, provider common.ExecutorProvider) *RunCommand {
	t.Helper()
	logrus.SetLevel(logrus.DebugLevel)
	logrus.SetOutput(io.Discard)

	cmd := &RunCommand{
		executorProviders: executors.NewProviderRegistry(map[string]common.ExecutorProvider{
			spilloverTestExecutor: provider,
		}),
		buildsHelper:      newBuildsHelper(),
		healthHelper:      newHealthHelper(),
		saturationTracker: newSaturationTracker(),
		configfile: configfile.New("", configfile.WithExistingConfig(
			&common.Config{User: "git"},
		), configfile.WithSystemID(common.UnknownSystemID)),
	}
	cmd.setupInternalMetrics()
	return cmd
}

func TestSpillover_PrimaryNoCapacityOpensSecondaryGate(t *testing.T) {
	primary := spilloverRunnerCfg("primary")
	secondary := spilloverRunnerCfg("secondary", "primary")

	provider := common.NewMockExecutorProvider(t)
	provider.On("Acquire", mock.Anything).
		Return(nil, &common.NoFreeExecutorError{Message: "no free machines"})

	cmd := newSpilloverTestCommand(t, provider)
	cmd.buildsHelper.getRunnerCounter(primary).adaptiveConcurrencyLimit = 100

	// Before any saturation events, the secondary's gate must be closed.
	require.False(t, cmd.saturationTracker.isGateOpen(secondary),
		"secondary should not be polling before any primary saturation")

	// Running processRunner on the primary now should observe NoFreeExecutor
	// and mark the primary saturated with reason="no_capacity".
	runners := make(chan *common.RunnerConfig, 1)
	err := cmd.processRunner(0, primary, runners)
	require.Error(t, err, "Acquire returned NoFreeExecutorError, processRunner must surface it")

	assert.True(t, cmd.saturationTracker.isSaturated("primary", time.Minute),
		"primary must be marked saturated after Acquire returns NoFreeExecutorError")
	assert.True(t, cmd.saturationTracker.isGateOpen(secondary),
		"secondary's gate must be open once the primary it depends on is saturated")

	noCapacityCount := testutil.ToFloat64(cmd.saturationTracker.saturationEvents.WithLabelValues(
		primary.ShortDescription(), primary.Name, primary.GetSystemID(), SaturationReasonNoCapacity))
	limitHitCount := testutil.ToFloat64(cmd.saturationTracker.saturationEvents.WithLabelValues(
		primary.ShortDescription(), primary.Name, primary.GetSystemID(), SaturationReasonLimitHit))
	assert.Equal(t, float64(1), noCapacityCount, "saturation event must be recorded with no_capacity reason")
	assert.Equal(t, float64(0), limitHitCount, "limit_hit reason must not be incremented on NoFreeExecutorError path")
}

func TestSpillover_PrimaryLimitHitMarksLimitReason(t *testing.T) {
	primary := spilloverRunnerCfg("primary")
	secondary := spilloverRunnerCfg("secondary", "primary")

	// No Acquire calls expected: acquireBuild fails before we reach Acquire.
	provider := common.NewMockExecutorProvider(t)

	cmd := newSpilloverTestCommand(t, provider)

	// Saturate the primary's local build slots by pre-acquiring them up to
	// Limit (=1 via spilloverRunnerCfg) so the next acquireBuild call fails.
	counter := cmd.buildsHelper.getRunnerCounter(primary)
	counter.adaptiveConcurrencyLimit = 100
	require.True(t, cmd.buildsHelper.acquireBuild(primary), "first acquireBuild must succeed")
	t.Cleanup(func() { cmd.buildsHelper.releaseBuild(primary) })

	runners := make(chan *common.RunnerConfig, 1)
	err := cmd.processRunner(0, primary, runners)
	require.NoError(t, err, "acquireBuild failure is not an error from processRunner's POV")

	assert.True(t, cmd.saturationTracker.isSaturated("primary", time.Minute),
		"primary must be marked saturated when its build slots are full")
	assert.True(t, cmd.saturationTracker.isGateOpen(secondary),
		"secondary's gate must open when the primary hits its concurrent-build limit")

	limitHitCount := testutil.ToFloat64(cmd.saturationTracker.saturationEvents.WithLabelValues(
		primary.ShortDescription(), primary.Name, primary.GetSystemID(), SaturationReasonLimitHit))
	noCapacityCount := testutil.ToFloat64(cmd.saturationTracker.saturationEvents.WithLabelValues(
		primary.ShortDescription(), primary.Name, primary.GetSystemID(), SaturationReasonNoCapacity))
	assert.Equal(t, float64(1), limitHitCount, "saturation event must be recorded with limit_hit reason")
	assert.Equal(t, float64(0), noCapacityCount, "no_capacity reason must not be incremented on limit-hit path")
}

func TestSpillover_PrimarySuccessClosesSecondaryGate(t *testing.T) {
	primary := spilloverRunnerCfg("primary")
	secondary := spilloverRunnerCfg("secondary", "primary")

	provider := common.NewMockExecutorProvider(t)
	// First call fails: simulates the saturation window opening the gate.
	// Second call succeeds: simulates the primary recovering, which must
	// clear the gate even though we never run a real build (RequestJob
	// returns no job, so processBuildOnRunner exits cleanly).
	provider.On("Acquire", mock.Anything).
		Return(nil, &common.NoFreeExecutorError{Message: "no free machines"}).Once()
	provider.On("Acquire", mock.Anything).Return(nil, nil).Once()
	provider.On("Release", mock.Anything, mock.Anything).Return(nil)
	provider.On("GetFeatures", mock.Anything).Return(nil)

	network := common.NewMockNetwork(t)
	network.On("RequestJob", mock.Anything, mock.Anything, mock.Anything).
		Return((*spec.Job)(nil), true)

	cmd := newSpilloverTestCommand(t, provider)
	cmd.network = network
	cmd.buildsHelper.getRunnerCounter(primary).adaptiveConcurrencyLimit = 100

	runners := make(chan *common.RunnerConfig, 1)

	// First call: NoFreeExecutor → gate opens.
	_ = cmd.processRunner(0, primary, runners)
	require.True(t, cmd.saturationTracker.isGateOpen(secondary),
		"sanity: secondary gate must be open after primary saturated")

	// Second call: success → gate must close immediately.
	require.NoError(t, cmd.processRunner(0, primary, runners),
		"successful Acquire path must not return an error when RequestJob yields no job")

	assert.False(t, cmd.saturationTracker.isSaturated("primary", time.Hour),
		"successful Acquire must clear the primary's saturation timestamp")
	assert.False(t, cmd.saturationTracker.isGateOpen(secondary),
		"secondary's gate must close as soon as the primary recovers")
}

func TestSpillover_ChainPropagatesThroughGates(t *testing.T) {
	// Three-tier chain: tertiary → secondary → primary. Each tier should
	// only open once the tier immediately above it has saturated; saturating
	// the primary alone must NOT open the tertiary's gate.
	primary := spilloverRunnerCfg("primary")
	secondary := spilloverRunnerCfg("secondary", "primary")
	tertiary := spilloverRunnerCfg("tertiary", "secondary")

	provider := common.NewMockExecutorProvider(t)
	provider.On("Acquire", mock.Anything).
		Return(nil, &common.NoFreeExecutorError{Message: "no free machines"})

	cmd := newSpilloverTestCommand(t, provider)
	cmd.buildsHelper.getRunnerCounter(primary).adaptiveConcurrencyLimit = 100
	cmd.buildsHelper.getRunnerCounter(secondary).adaptiveConcurrencyLimit = 100

	runners := make(chan *common.RunnerConfig, 1)

	// Initial: no gates open beyond the always-open primary.
	require.True(t, cmd.saturationTracker.isGateOpen(primary))
	require.False(t, cmd.saturationTracker.isGateOpen(secondary))
	require.False(t, cmd.saturationTracker.isGateOpen(tertiary))

	// Saturate the primary. Secondary opens; tertiary must stay closed
	// because it depends on the secondary, not the primary directly.
	_ = cmd.processRunner(0, primary, runners)
	assert.True(t, cmd.saturationTracker.isGateOpen(secondary),
		"secondary's gate opens when its primary saturates")
	assert.False(t, cmd.saturationTracker.isGateOpen(tertiary),
		"tertiary's gate must NOT open just because the grandparent saturated; chainability is one-hop")

	// Now saturate the secondary. Tertiary opens.
	_ = cmd.processRunner(0, secondary, runners)
	assert.True(t, cmd.saturationTracker.isGateOpen(tertiary),
		"tertiary's gate opens once its direct dependency (secondary) saturates")
}

func TestSpillover_GatedRunnerEmitsPickupAndSkipMetrics(t *testing.T) {
	// Verify the two counters fire on the right paths:
	//   - feedRunner returns early because gate closed   → skipped_total++
	//   - gated runner reaches successful Acquire        → events_total++
	primary := spilloverRunnerCfg("primary")
	secondary := spilloverRunnerCfg("secondary", "primary")

	provider := common.NewMockExecutorProvider(t)
	provider.On("Acquire", mock.Anything).Return(nil, nil)
	provider.On("Release", mock.Anything, mock.Anything).Return(nil)
	provider.On("GetFeatures", mock.Anything).Return(nil)

	network := common.NewMockNetwork(t)
	network.On("RequestJob", mock.Anything, mock.Anything, mock.Anything).
		Return((*spec.Job)(nil), true)

	cmd := newSpilloverTestCommand(t, provider)
	cmd.network = network
	cmd.buildsHelper.getRunnerCounter(secondary).adaptiveConcurrencyLimit = 100

	// Drive feedRunner directly with the closed gate. It must skip and
	// increment the skipped counter without touching the runner channel.
	feed := make(chan *common.RunnerConfig, 1)
	cmd.feedRunner(secondary, feed)
	assert.Empty(t, feed, "feedRunner must not deliver to channel while spillover gate is closed")

	skippedLabels := []string{secondary.ShortDescription(), secondary.Name, secondary.GetSystemID()}
	assert.Equal(t, float64(1),
		testutil.ToFloat64(cmd.saturationTracker.spilloverFeedSkipped.WithLabelValues(skippedLabels...)),
		"closed gate must increment spillover_feed_skipped_total")
	assert.Equal(t, float64(0),
		testutil.ToFloat64(cmd.saturationTracker.spilloverEvents.WithLabelValues(skippedLabels...)),
		"spillover_events_total must only tick on actual pickup")

	// Force the gate open by marking the primary saturated, then run
	// processRunner on the secondary. A successful Acquire records the
	// spillover pickup.
	cmd.saturationTracker.markSaturated(primary, SaturationReasonNoCapacity)
	require.True(t, cmd.saturationTracker.isGateOpen(secondary), "sanity: gate must be open before pickup")

	runners := make(chan *common.RunnerConfig, 1)
	require.NoError(t, cmd.processRunner(0, secondary, runners))

	assert.Equal(t, float64(1),
		testutil.ToFloat64(cmd.saturationTracker.spilloverEvents.WithLabelValues(skippedLabels...)),
		"successful Acquire on a gated runner must increment spillover_events_total")
}

func TestSaturationTracker_ConcurrentAccessIsRaceFree(t *testing.T) {
	// Run this under -race. Hammers the tracker's mutex from many goroutines
	// to confirm the gate-check + mark paths are safe under contention.
	tr := newSaturationTracker()
	primary := newRunnerForTracker("primary", "tok-p")
	secondary := newRunnerForTracker("secondary", "tok-s", "primary")

	const goroutines = 16
	const iterations = 2000

	var wg sync.WaitGroup
	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		go func(id int) {
			defer wg.Done()
			for j := 0; j < iterations; j++ {
				switch (id + j) % 4 {
				case 0:
					tr.markSaturated(primary, SaturationReasonNoCapacity)
				case 1:
					tr.markSaturated(primary, SaturationReasonLimitHit)
				case 2:
					tr.markAvailable(primary)
				case 3:
					_ = tr.isGateOpen(secondary)
					_ = tr.observeGate(secondary, tr.isGateOpen(secondary))
				}
			}
		}(i)
	}
	wg.Wait()
}
