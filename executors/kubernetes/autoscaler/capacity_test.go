//go:build !integration

package autoscaler

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestRequiredPods(t *testing.T) {
	tests := []struct {
		name     string
		info     CapacityInfo
		expected int
	}{
		{
			name: "no change needed - at target",
			info: CapacityInfo{
				CurrentPods: 5,
				Policy:      Policy{IdleCount: 5},
			},
			expected: 0,
		},
		{
			name: "scale up to meet idle count",
			info: CapacityInfo{
				CurrentPods: 2,
				Policy:      Policy{IdleCount: 5},
			},
			expected: 3,
		},
		{
			name: "scale down to meet idle count",
			info: CapacityInfo{
				CurrentPods: 10,
				Policy:      Policy{IdleCount: 5},
			},
			expected: -5,
		},
		{
			name: "scale to zero",
			info: CapacityInfo{
				CurrentPods: 5,
				Policy:      Policy{IdleCount: 0},
			},
			expected: -5,
		},
		{
			name: "scale factor increases desired",
			info: CapacityInfo{
				CurrentPods: 2,
				ActiveJobs:  10,
				Policy: Policy{
					IdleCount:   2,
					ScaleFactor: 0.5, // 10 * 0.5 = 5 > 2
				},
			},
			expected: 3, // want 5, have 2
		},
		{
			name: "scale factor with limit",
			info: CapacityInfo{
				CurrentPods: 2,
				ActiveJobs:  100,
				Policy: Policy{
					IdleCount:        2,
					ScaleFactor:      0.5, // 100 * 0.5 = 50, but limited to 10
					ScaleFactorLimit: 10,
				},
			},
			expected: 8, // want 10, have 2
		},
		{
			name: "idle count higher than scale factor",
			info: CapacityInfo{
				CurrentPods: 2,
				ActiveJobs:  2,
				Policy: Policy{
					IdleCount:   5,
					ScaleFactor: 0.5, // 2 * 0.5 = 1 < 5
				},
			},
			expected: 3, // want 5, have 2
		},
		{
			name: "respect max pods on scale up",
			info: CapacityInfo{
				CurrentPods: 8,
				MaxPods:     10,
				Policy:      Policy{IdleCount: 15},
			},
			expected: 2, // want 15, but can only add 2 more
		},
		{
			name: "max pods doesn't affect scale down",
			info: CapacityInfo{
				CurrentPods: 15,
				MaxPods:     10,
				Policy:      Policy{IdleCount: 5},
			},
			expected: -10, // should scale down to 5
		},
		{
			name: "already at max pods",
			info: CapacityInfo{
				CurrentPods: 10,
				MaxPods:     10,
				Policy:      Policy{IdleCount: 15},
			},
			expected: 0,
		},
		{
			name: "zero max pods means unlimited",
			info: CapacityInfo{
				CurrentPods: 10,
				MaxPods:     0,
				Policy:      Policy{IdleCount: 100},
			},
			expected: 90,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := RequiredPods(tt.info)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestRequiredPodsWithDefaultPolicy(t *testing.T) {
	info := CapacityInfo{
		CurrentPods: 5,
		Policy:      DefaultPolicy,
	}
	
	// DefaultPolicy has IdleCount=0, so should scale down to 0
	result := RequiredPods(info)
	assert.Equal(t, -5, result)
}

func TestRequiredPodsIntegration(t *testing.T) {
	// Simulate a realistic scenario with policy changes throughout the day
	
	policies := PolicyList{
		{
			Periods:   []string{"* * * * *"}, // default: no idle pods
			Timezone:  "UTC",
			IdleCount: 0,
			IdleTime:  5 * time.Minute,
		},
		{
			Periods:   []string{"* 8-17 * * mon-fri"}, // business hours: 5 idle pods
			Timezone:  "UTC",
			IdleCount: 5,
			IdleTime:  30 * time.Minute,
		},
	}
	err := policies.ParseAll()
	if err != nil {
		t.Fatal(err)
	}

	// Monday 6am - before business hours
	earlyMorning := time.Date(2024, 1, 15, 6, 0, 0, 0, time.UTC)
	policy := policies.Active(earlyMorning)
	assert.Equal(t, 0, RequiredPods(CapacityInfo{CurrentPods: 0, Policy: policy}))
	
	// Monday 9am - business hours start
	businessHours := time.Date(2024, 1, 15, 9, 0, 0, 0, time.UTC)
	policy = policies.Active(businessHours)
	assert.Equal(t, 5, RequiredPods(CapacityInfo{CurrentPods: 0, Policy: policy}))
	
	// Monday 6pm - after business hours
	afterHours := time.Date(2024, 1, 15, 18, 0, 0, 0, time.UTC)
	policy = policies.Active(afterHours)
	assert.Equal(t, -5, RequiredPods(CapacityInfo{CurrentPods: 5, Policy: policy}))
}
