//go:build !integration

package autoscaler

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestDesiredPods(t *testing.T) {
	tests := []struct {
		name     string
		info     CapacityInfo
		expected int
	}{
		{
			name: "idle count only",
			info: CapacityInfo{
				Policy: Policy{IdleCount: 5},
			},
			expected: 5,
		},
		{
			name: "zero idle count",
			info: CapacityInfo{
				Policy: Policy{IdleCount: 0},
			},
			expected: 0,
		},
		{
			name: "scale factor increases desired",
			info: CapacityInfo{
				ActiveJobs: 10,
				Policy: Policy{
					IdleCount:   2,
					ScaleFactor: 0.5, // 10 * 0.5 = 5 > 2
				},
			},
			expected: 5,
		},
		{
			name: "scale factor with limit",
			info: CapacityInfo{
				ActiveJobs: 100,
				Policy: Policy{
					IdleCount:        2,
					ScaleFactor:      0.5, // 100 * 0.5 = 50, but limited to 10
					ScaleFactorLimit: 10,
				},
			},
			expected: 10,
		},
		{
			name: "idle count higher than scale factor",
			info: CapacityInfo{
				ActiveJobs: 2,
				Policy: Policy{
					IdleCount:   5,
					ScaleFactor: 0.5, // 2 * 0.5 = 1 < 5
				},
			},
			expected: 5,
		},
		{
			name: "respect max pods",
			info: CapacityInfo{
				MaxPods: 10,
				Policy:  Policy{IdleCount: 15},
			},
			expected: 10,
		},
		{
			name: "zero max pods means unlimited",
			info: CapacityInfo{
				MaxPods: 0,
				Policy:  Policy{IdleCount: 100},
			},
			expected: 100,
		},
		{
			name: "max pods with scale factor",
			info: CapacityInfo{
				MaxPods:    5,
				ActiveJobs: 100,
				Policy: Policy{
					IdleCount:   2,
					ScaleFactor: 0.5, // would be 50, but capped at 5
				},
			},
			expected: 5,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := DesiredPods(tt.info)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestDesiredPodsWithDefaultPolicy(t *testing.T) {
	info := CapacityInfo{
		Policy: DefaultPolicy,
	}

	// DefaultPolicy has IdleCount=0
	result := DesiredPods(info)
	assert.Equal(t, 0, result)
}

func TestDesiredPodsIntegration(t *testing.T) {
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
	assert.Equal(t, 0, DesiredPods(CapacityInfo{Policy: policy}))

	// Monday 9am - business hours start
	businessHours := time.Date(2024, 1, 15, 9, 0, 0, 0, time.UTC)
	policy = policies.Active(businessHours)
	assert.Equal(t, 5, DesiredPods(CapacityInfo{Policy: policy}))

	// Monday 6pm - after business hours
	afterHours := time.Date(2024, 1, 15, 18, 0, 0, 0, time.UTC)
	policy = policies.Active(afterHours)
	assert.Equal(t, 0, DesiredPods(CapacityInfo{Policy: policy}))
}
