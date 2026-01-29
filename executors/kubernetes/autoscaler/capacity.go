package autoscaler

import (
	"math"
)

// CapacityInfo contains information about current capacity state.
type CapacityInfo struct {
	// CurrentPods is the current number of pause pods.
	CurrentPods int

	// MaxPods is the maximum number of pause pods allowed.
	// 0 means unlimited.
	MaxPods int

	// ActiveJobs is the number of currently running jobs.
	ActiveJobs int

	// Policy is the currently active scaling policy.
	Policy Policy
}

// RequiredPods calculates how many pause pods should exist based on the
// current state and active policy. Returns positive number to scale up,
// negative to scale down, or zero for no change.
func RequiredPods(info CapacityInfo) int {
	// Calculate desired idle capacity
	desired := info.Policy.IdleCount

	// Apply scale factor if configured
	if info.Policy.ScaleFactor > 0 {
		scaled := int(math.Ceil(info.Policy.ScaleFactor * float64(info.ActiveJobs)))
		if info.Policy.ScaleFactorLimit > 0 {
			scaled = min(scaled, info.Policy.ScaleFactorLimit)
		}
		desired = max(desired, scaled)
	}

	// Calculate required change
	required := desired - info.CurrentPods

	// Don't exceed max pods
	if info.MaxPods > 0 && required > 0 {
		maxIncrease := info.MaxPods - info.CurrentPods
		required = min(required, maxIncrease)
	}

	return required
}
