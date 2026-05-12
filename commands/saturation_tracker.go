package commands

import (
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

// saturationTracker records when each runner most recently failed to acquire
// capacity (NoFreeExecutorError from the executor provider, or hitting its
// concurrent-build limit). Used by the [[runners.spillover]] gate so that a
// secondary runner only starts polling for jobs once every primary it lists in
// `spillover.from` has been saturated within the configured hold window.
//
// State is keyed on runner name because that's the identifier operators write
// in `spillover.from = ["..."]`. Names are not guaranteed unique by the schema
// but are unique in every real configuration. When duplicates exist the
// tracker reflects whichever runner most recently transitioned.
type saturationTracker struct {
	mu sync.Mutex
	// lastSaturated[name] is the time the runner most recently observed
	// NoFreeExecutorError. Zero value means "never saturated since startup".
	lastSaturated map[string]time.Time

	spilloverEvents *prometheus.CounterVec
	saturationState *prometheus.GaugeVec
}

func newSaturationTracker() saturationTracker {
	return saturationTracker{
		lastSaturated: map[string]time.Time{},
		spilloverEvents: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "gitlab_runner_spillover_events_total",
				Help: "Total number of times a spillover-gated runner successfully acquired capacity because its primaries were saturated.",
			},
			[]string{"runner", "runner_name", "system_id"},
		),
		saturationState: prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Name: "gitlab_runner_saturated",
				Help: "1 when a runner's most recent capacity acquisition reported saturation within the configured spillover.hold window, 0 otherwise.",
			},
			[]string{"runner", "runner_name", "system_id"},
		),
	}
}

// markSaturated records that runner has just failed to acquire capacity.
func (s *saturationTracker) markSaturated(runner *common.RunnerConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if runner.Name == "" {
		return
	}
	s.lastSaturated[runner.Name] = time.Now()
	s.saturationState.WithLabelValues(runner.ShortDescription(), runner.Name, runner.GetSystemID()).Set(1)
}

// markAvailable records that runner has just successfully acquired capacity.
// We clear the saturation timestamp so that the secondary's gate closes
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

// isSaturated reports whether the runner with the given name was last marked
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

// isGateOpen returns true when the runner has no spillover gate, or when every
// runner listed in spillover.from is currently saturated within hold. False
// means the runner should skip this poll iteration.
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

// recordSpilloverPickup increments the spillover-events counter for the given
// runner. Call this only when a spillover-gated runner successfully acquired
// capacity, so the counter precisely reflects "spillover fired" rather than
// "secondary runner polled".
func (s *saturationTracker) recordSpilloverPickup(runner *common.RunnerConfig) {
	if runner == nil || runner.Spillover == nil || len(runner.Spillover.From) == 0 {
		return
	}
	s.spilloverEvents.WithLabelValues(runner.ShortDescription(), runner.Name, runner.GetSystemID()).Inc()
}

func (s *saturationTracker) Describe(ch chan<- *prometheus.Desc) {
	s.spilloverEvents.Describe(ch)
	s.saturationState.Describe(ch)
}

func (s *saturationTracker) Collect(ch chan<- prometheus.Metric) {
	s.spilloverEvents.Collect(ch)
	s.saturationState.Collect(ch)
}
