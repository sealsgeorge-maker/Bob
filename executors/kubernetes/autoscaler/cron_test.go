//go:build !integration

package autoscaler

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseCron(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		tz      string
		wantErr bool
	}{
		{
			name:  "all wildcards",
			input: "* * * * *",
		},
		{
			name:  "specific values",
			input: "0 9 * * mon-fri",
		},
		{
			name:  "ranges",
			input: "0-30 8-17 * * *",
		},
		{
			name:  "steps",
			input: "*/5 * * * *",
		},
		{
			name:  "with timezone",
			input: "* * * * *",
			tz:    "America/New_York",
		},
		{
			name:    "invalid format",
			input:   "* * *",
			wantErr: true,
		},
		{
			name:    "invalid timezone",
			input:   "* * * * *",
			tz:      "Invalid/Timezone",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sched, err := ParseCron(tt.input, tt.tz)
			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.NotNil(t, sched)
		})
	}
}

func TestScheduleContains(t *testing.T) {
	tests := []struct {
		name     string
		cron     string
		tz       string
		time     time.Time
		contains bool
	}{
		{
			name:     "all wildcards matches any time",
			cron:     "* * * * *",
			tz:       "UTC",
			time:     time.Date(2024, 1, 15, 10, 30, 0, 0, time.UTC),
			contains: true,
		},
		{
			name:     "specific hour matches",
			cron:     "* 10 * * *",
			tz:       "UTC",
			time:     time.Date(2024, 1, 15, 10, 30, 0, 0, time.UTC),
			contains: true,
		},
		{
			name:     "specific hour does not match",
			cron:     "* 10 * * *",
			tz:       "UTC",
			time:     time.Date(2024, 1, 15, 11, 30, 0, 0, time.UTC),
			contains: false,
		},
		{
			name:     "hour range matches",
			cron:     "* 8-17 * * *",
			tz:       "UTC",
			time:     time.Date(2024, 1, 15, 10, 30, 0, 0, time.UTC),
			contains: true,
		},
		{
			name:     "hour range does not match",
			cron:     "* 8-17 * * *",
			tz:       "UTC",
			time:     time.Date(2024, 1, 15, 18, 30, 0, 0, time.UTC),
			contains: false,
		},
		{
			name:     "weekday matches monday",
			cron:     "* * * * mon",
			tz:       "UTC",
			time:     time.Date(2024, 1, 15, 10, 30, 0, 0, time.UTC), // Monday
			contains: true,
		},
		{
			name:     "weekday does not match tuesday",
			cron:     "* * * * mon",
			tz:       "UTC",
			time:     time.Date(2024, 1, 16, 10, 30, 0, 0, time.UTC), // Tuesday
			contains: false,
		},
		{
			name:     "weekday range mon-fri matches wednesday",
			cron:     "* * * * mon-fri",
			tz:       "UTC",
			time:     time.Date(2024, 1, 17, 10, 30, 0, 0, time.UTC), // Wednesday
			contains: true,
		},
		{
			name:     "weekday range mon-fri does not match saturday",
			cron:     "* * * * mon-fri",
			tz:       "UTC",
			time:     time.Date(2024, 1, 20, 10, 30, 0, 0, time.UTC), // Saturday
			contains: false,
		},
		{
			name:     "business hours",
			cron:     "* 8-17 * * mon-fri",
			tz:       "UTC",
			time:     time.Date(2024, 1, 15, 10, 30, 0, 0, time.UTC), // Monday 10:30
			contains: true,
		},
		{
			name:     "outside business hours - weekend",
			cron:     "* 8-17 * * mon-fri",
			tz:       "UTC",
			time:     time.Date(2024, 1, 20, 10, 30, 0, 0, time.UTC), // Saturday 10:30
			contains: false,
		},
		{
			name:     "outside business hours - evening",
			cron:     "* 8-17 * * mon-fri",
			tz:       "UTC",
			time:     time.Date(2024, 1, 15, 20, 30, 0, 0, time.UTC), // Monday 20:30
			contains: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sched, err := ParseCron(tt.cron, tt.tz)
			require.NoError(t, err)
			assert.Equal(t, tt.contains, sched.Contains(tt.time))
		})
	}
}
