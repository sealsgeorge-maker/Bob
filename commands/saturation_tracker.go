package commands

import (
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

// Reasons recorded on saturation events. limit_hit means the worker reached
// its own concurrent-build ceiling (operator config concern); no_capacity
// means the executor provider returned NoFreeExecutorError (idle pool empty
// and the cloud either rejecting creates or hitting MaxGrowthRate / Limit).
// They look identical from a "gate closed" perspective but mean very
// different things to an SRE diagnosing why spillover is firing.
const (
	SaturationReasonLimitHit   = "limit_hit"
	SaturationReasonNoCapacity = "no_capacity"
)

// saturationTracker records when each worker most recently failed to acquire
// capacity. Used by the [runners.spillover] gate so that a secondary worker
// only starts polling for jobs once every primary it lists in `spillover.from`
// has been saturated within the configured hold window.
//
// State is keyed on worker name because that's the identifier operators write
// in `spillover.from = ["..."]`. Names are not guaranteed unique by the schema
// but are unique in every real configuration. When duplicates exist the
// tracker reflects whichever worker most recently transitioned.
type saturationTracker struct {
	mu sync.Mutex
	// lastSaturated[name] is the time the runner most recently observed
	// saturation. Zero value means "never saturated since startup".
	lastSaturated map[string]time.Time
	// lastGateOpen[name] is the previously-observed gate state per worker,
	// used to detect open<->closed transitions for Info-level logging in
	// feedRunner. Absence means "never observed yet"; the first observation
	// is treated as a transition from open (the implicit default) only when
	// it lands on closed, so we don't log "still open" on every startup.
	lastGateOpen map[string]bool

	spilloverEvents      *prometheus.CounterVec
	spilloverFeedSkipped *prometheus.CounterVec
	saturationEvents     *prometheus.CounterVec
	saturationState      *prometheus.GaugeVec
}

func newSaturationTracker() saturationTracker {
	return saturationTracker{
		lastSaturated: map[string]time.Time{},
		lastGateOpen:  map[string]bool{},
		spilloverEvents: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "gitlab_runner_spillover_events_total",
				Help: "Total number of times a spillover-gated worker successfully acquired capacity because its primaries were saturated.",
			},
			[]string{"runner", "runner_name", "system_id"},
		),
		spilloverFeedSkipped: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "gitlab_runner_spillover_feed_skipped_total",
				Help: "Total number of times a spillover-gated worker was held back from polling because its primaries were not yet saturated. Pairs with spillover_events_total to show how often the gate is actively engaging.",
			},
			[]string{"runner", "runner_name", "system_id"},
		),
		saturationEvents: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "gitlab_runner_saturation_events_total",
				Help: "Total number of saturation events per worker, broken down by reason: limit_hit (concurrent-build ceiling) or no_capacity (executor provider returned NoFreeExecutorError).",
			},
			[]string{"runner", "runner_name", "system_id", "reason"},
		),
		saturationState: prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Name: "gitlab_runner_saturated",
				Help: "1 when a worker's most recent capacity acquisition reported saturation within the configured spillover.hold window, 0 otherwise.",
			},
			[]string{"runner", "runner_name", "system_id"},
		),
	}
}

// markSaturated records that worker has just failed to acquire capacity for
// the given reason. reason must be one of the SaturationReason* constants.
func (s *saturationTracker) markSaturated(runner *common.RunnerConfig, reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if runner.Name == "" {
		return
	}
	s.lastSaturated[runner.Name] = time.Now()
	labels := []string{runner.ShortDescription(), runner.Name, runner.GetSystemID()}
	s.saturationState.WithLabelValues(labels...).Set(1)
	s.saturationEvents.WithLabelValues(append(labels, reason)...).Inc()
}

// markAvailable records that worker has just successfully acquired capacity.
// We clear the saturation timestamp so that any secondary worker's gate closes
// immediately on the next tick rather than waiting out the hold window.
func (s *saturationTracker) markAvailable(runner *common.RunnerConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if runner.Name == "" {
		return
	}
	delete(s.lastSaturated, runner.Name)
	s.saturationState.WithLabelValues(runner.ShortDescription(), runner.Name, runner.GetSystemID()).Set(0)
}

// isSaturated reports whether the worker with the given name was last marked
// saturated within hold. Unknown names return false (never saturated yet).
func (s *saturationTracker) isSaturated(name string, hold time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	t, ok := s.lastSaturated[name]
	if !ok {
		return false
	}
	return time.Since(t) <= hold
}

// isGateOpen returns true when the worker has no spillover gate, or when every
// worker listed in spillover.from is currently saturated within hold. False
// means the worker should skip this poll iteration.
//
// Unknown names in `from` are conservatively treated as not-saturated (gate
// closed). Validate() rejects unknown names at config-load, so reaching this
// code with an unknown name means the operator changed the config since load
// and we'd rather under-poll the secondary than spill prematurely.
func (s *saturationTracker) isGateOpen(runner *common.RunnerConfig) bool {
	if runner == nil || runner.Spillover == nil || len(runner.Spillover.From) == 0 {
		return true
	}
	hold := runner.Spillover.GetHold()
	for _, name := range runner.Spillover.From {
		if !s.isSaturated(name, hold) {
			return false
		}
	}
	return true
}

// observeGate records the current gate state for the worker and reports
// whether it represents a transition from the previous observation. The
// first observation counts as a transition only if the gate is closed; we
// don't log every "still open" startup state.
func (s *saturationTracker) observeGate(runner *common.RunnerConfig, open bool) (transitioned bool) {
	if runner == nil || runner.Name == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	prev, seen := s.lastGateOpen[runner.Name]
	s.lastGateOpen[runner.Name] = open
	if !seen {
		// First observation: only consider it a transition if we're closing
		// the gate, since "open" is the implicit default for any runner.
		return !open
	}
	return prev != open
}

// recordFeedSkipped increments the gate-skipped feed counter for a worker
// whose spillover gate is currently closed.
func (s *saturationTracker) recordFeedSkipped(runner *common.RunnerConfig) {
	if runner == nil || runner.Spillover == nil || len(runner.Spillover.From) == 0 {
		return
	}
	s.spilloverFeedSkipped.WithLabelValues(runner.ShortDescription(), runner.Name, runner.GetSystemID()).Inc()
}

// recordSpilloverPickup increments the spillover-events counter for the given
// worker. Call this only when a spillover-gated worker successfully acquired
// capacity, so the counter precisely reflects "spillover fired" rather than
// "secondary worker polled".
func (s *saturationTracker) recordSpilloverPickup(runner *common.RunnerConfig) {
	if runner == nil || runner.Spillover == nil || len(runner.Spillover.From) == 0 {
		return
	}
	s.spilloverEvents.WithLabelValues(runner.ShortDescription(), runner.Name, runner.GetSystemID()).Inc()
}

func (s *saturationTracker) Describe(ch chan<- *prometheus.Desc) {
	s.spilloverEvents.Describe(ch)
	s.spilloverFeedSkipped.Describe(ch)
	s.saturationEvents.Describe(ch)
	s.saturationState.Describe(ch)
}

func (s *saturationTracker) Collect(ch chan<- prometheus.Metric) {
	s.spilloverEvents.Collect(ch)
	s.spilloverFeedSkipped.Collect(ch)
	s.saturationEvents.Collect(ch)
	s.saturationState.Collect(ch)
}
