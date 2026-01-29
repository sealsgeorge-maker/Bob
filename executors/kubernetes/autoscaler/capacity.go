package autoscaler

import (
	"math"
)

// CapacityInfo contains information about current capacity state.
type CapacityInfo struct {
	// MaxPods is the maximum number of pause pods allowed.
	// 0 means unlimited.
	MaxPods int

	// ActiveJobs is the number of currently running jobs.
	ActiveJobs int

	// Policy is the currently active scaling policy.
	Policy Policy
}

// DesiredPods calculates how many pause pods should exist based on the
// current state and active policy.
func DesiredPods(info CapacityInfo) int {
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

	// Don't exceed max pods
	if info.MaxPods > 0 {
		desired = min(desired, info.MaxPods)
	}

	return desired
}
