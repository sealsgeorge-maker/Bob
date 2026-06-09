package taskscaler

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/go-hclog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/fleeting/fleeting"
	dummy "gitlab.com/gitlab-org/fleeting/fleeting/plugin/fleeting-plugin-dummy"
	"gitlab.com/gitlab-org/fleeting/fleeting/provider"
	taskscalermetrics "gitlab.com/gitlab-org/fleeting/taskscaler/mocks/metrics"
	"gitlab.com/gitlab-org/fleeting/taskscaler/storage"
)

func TestTaskscalerIdleProvision(t *testing.T) {
	const (
		capacityPerInstance = 2
		idleCount           = 10
		acquireNum          = 1
		expectedInstances   = 6
	)

	group := &dummy.InstanceGroup{MaxSize: 1000}

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	ts, err := New(ctx, group, WithCapacityPerInstance(capacityPerInstance), WithUpdateInterval(time.Second), WithUpdateIntervalWhenExpecting(time.Second))
	require.NoError(t, err)

	ts.ConfigureSchedule(Schedule{
		IdleCount: idleCount,
	})

	for i := 0; i < acquireNum; i++ {
		name := fmt.Sprintf("task_%d", i)
		go ts.Acquire(ctx, name)
		defer ts.Release(name)
	}

	var running int
	for {
		time.Sleep(50 * time.Millisecond)

		if ctx.Err() != nil {
			break
		}

		for _, inst := range group.List() {
			// dummy instance group: move creating instances to running
			if inst.State == provider.StateCreating {
				group.SetInstanceState(inst.ID, provider.StateRunning)
				running++
			}
		}

		if running == expectedInstances {
			break
		}
	}

	assert.Equal(t, expectedInstances, running)
}

func TestReserveUnreserve(t *testing.T) {
	t.Run("reserve when not taking reservations", func(t *testing.T) {
		group := &dummy.InstanceGroup{MaxSize: 1000}
		ts, err := New(t.Context(), group)
		require.NoError(t, err)

		prevAvailable, prevPotential := ts.Capacity()
		assert.ErrorIs(t, ts.Reserve("abc"), ErrNoReservations)
		nextAvailable, nextPotential := ts.Capacity()

		assert.Equal(t, prevAvailable, nextAvailable)
		assert.Equal(t, prevPotential, nextPotential)
	})

	t.Run("reserve and unreserve", func(t *testing.T) {
		group := &dummy.InstanceGroup{MaxSize: 1000}
		ts, err := New(t.Context(), group, WithReservations())
		require.NoError(t, err)

		prevAvailable, prevPotential := ts.Capacity()
		assert.NoError(t, ts.Reserve("abc"))
		nextAvailable, nextPotential := ts.Capacity()

		assert.Equal(t, prevAvailable, nextAvailable)
		assert.Equal(t, prevPotential-1, nextPotential)

		prevAvailable, prevPotential = ts.Capacity()
		ts.Unreserve("abc")
		nextAvailable, nextPotential = ts.Capacity()

		assert.Equal(t, prevAvailable, nextAvailable)
		assert.Equal(t, prevPotential+1, nextPotential)
	})

	t.Run("unreserve unknown", func(t *testing.T) {
		group := &dummy.InstanceGroup{MaxSize: 1000}
		ts, err := New(t.Context(), group, WithReservations())
		require.NoError(t, err)

		prevAvailable, prevPotential := ts.Capacity()
		ts.Unreserve("abc")
		nextAvailable, nextPotential := ts.Capacity()

		assert.Equal(t, prevAvailable, nextAvailable)
		assert.Equal(t, prevPotential, nextPotential)
	})

	t.Run("reserve more than potential capacity", func(t *testing.T) {
		group := &dummy.InstanceGroup{MaxSize: 1000}
		ts, err := New(t.Context(), group, WithReservations())
		require.NoError(t, err)

		_, potential := ts.Capacity()

		for i := 0; i < potential; i++ {
			assert.NoError(t, ts.Reserve(fmt.Sprintf("acq-%d", i)))
		}

		assert.ErrorIs(t, ts.Reserve("one more"), ErrNoCapacity)
	})
}

func TestKeepReservedOnScaleDown(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	group := &dummy.InstanceGroup{MaxSize: 5}
	ts, err := New(t.Context(), group, WithReservations(), WithReservationThrottling())
	require.NoError(t, err)

	go configureScaleTransitions(ctx, group)

	// scale to 5
	ts.ConfigureSchedule(Schedule{IdleCount: 5})
	waitForIdleCapacity(t, ctx, ts, 5, true)

	// reserve all idle capacity (minus 1)
	for i := 0; i < ts.Schedule().IdleCount-1; i++ {
		assert.NoError(t, ts.Reserve(fmt.Sprintf("reserve-%d", i)), i)
	}

	// we cannot reserve the final idle slot
	assert.Error(t, ts.Reserve("reserve-not-allowed"))

	// Remove idle scale
	ts.ConfigureSchedule(Schedule{IdleCount: 0})

	// unreserve two, allow scaling down of two instances, but keep others
	ts.Unreserve("reserve-0")
	ts.Unreserve("reserve-1")

	// taskscaler should only scale down to 2, as the calculation takes into
	// account that we still have a capacity of 2 tasks reserved
	waitForIdleCapacity(t, ctx, ts, 2, false)
	instances := &ts.(*taskscaler).instances
	slots := instances.Slots()
	assert.Equal(t, 2, slots.Idle)
}

func TestPreemptiveReserveAcquire(t *testing.T) {
	type (
		capacity struct {
			available int
			potential int
		}

		expected struct {
			success       bool
			beforeReserve capacity
			afterReserve  capacity
			afterAcquire  capacity
		}
	)

	tests := map[string]struct {
		maxInstances         int
		capacityPerInstance  int
		maxUses              int
		idleCount            int
		expectedReservations []expected
	}{
		"idle scaling: 5 idle, 1 tasks per instance": {
			maxInstances:        10,
			capacityPerInstance: 1,
			idleCount:           5,
			expectedReservations: []expected{
				{true, capacity{5, 10}, capacity{4, 9}, capacity{4, 9}},
				{true, capacity{4, 9}, capacity{3, 8}, capacity{3, 8}},
				{true, capacity{3, 8}, capacity{2, 7}, capacity{2, 7}},
				{true, capacity{2, 7}, capacity{1, 6}, capacity{1, 6}},
				{true, capacity{1, 6}, capacity{0, 5}, capacity{0, 5}},
				{false, capacity{0, 5}, capacity{0, 5}, capacity{0, 5}},
			},
		},
		"idle scaling: 5 idle, 2 tasks per instance": {
			maxInstances:        3,
			capacityPerInstance: 2,
			idleCount:           5,
			expectedReservations: []expected{
				{true, capacity{6, 6}, capacity{5, 5}, capacity{5, 5}},
				{true, capacity{5, 5}, capacity{4, 4}, capacity{4, 4}},
				{true, capacity{4, 4}, capacity{3, 3}, capacity{3, 3}},
				{true, capacity{3, 3}, capacity{2, 2}, capacity{2, 2}},
				{true, capacity{2, 2}, capacity{1, 1}, capacity{1, 1}},
				{true, capacity{1, 1}, capacity{0, 0}, capacity{0, 0}},
				{false, capacity{0, 0}, capacity{0, 0}, capacity{0, 0}},
			},
		},
		"idle scaling: 5 idle, 3 max use, 2 tasks per instance": {
			maxInstances:        3,
			capacityPerInstance: 2,
			maxUses:             3,
			idleCount:           5,
			expectedReservations: []expected{
				{true, capacity{6, 6}, capacity{5, 5}, capacity{5, 5}},
				{true, capacity{5, 5}, capacity{4, 4}, capacity{4, 4}},
				{true, capacity{4, 4}, capacity{3, 3}, capacity{3, 3}},
				{true, capacity{3, 3}, capacity{2, 2}, capacity{2, 2}},
				{true, capacity{2, 2}, capacity{1, 1}, capacity{1, 1}},
				{true, capacity{1, 1}, capacity{0, 0}, capacity{0, 0}},
				{false, capacity{0, 0}, capacity{0, 0}, capacity{0, 0}},
			},
		},
		"idle scaling: 3 idle, 1 max use, 1 tasks per instance": {
			maxInstances:        3,
			capacityPerInstance: 1,
			maxUses:             1,
			idleCount:           3,
			expectedReservations: []expected{
				{true, capacity{3, 3}, capacity{2, 2}, capacity{2, 2}},
				{true, capacity{2, 2}, capacity{1, 1}, capacity{1, 1}},
				{true, capacity{1, 1}, capacity{0, 0}, capacity{0, 0}},
				{false, capacity{0, 0}, capacity{0, 0}, capacity{0, 0}},
			},
		},
		"on demand: 3 tasks per instance": {
			maxInstances:        3,
			capacityPerInstance: 3,
			idleCount:           0,
			expectedReservations: []expected{
				{true, capacity{0, 9}, capacity{0, 8}, capacity{2, 8}},
				{true, capacity{2, 8}, capacity{1, 7}, capacity{1, 7}},
				{true, capacity{1, 7}, capacity{0, 6}, capacity{0, 6}},
				{true, capacity{0, 6}, capacity{0, 5}, capacity{2, 5}},
				{true, capacity{2, 5}, capacity{1, 4}, capacity{1, 4}},
				{true, capacity{1, 4}, capacity{0, 3}, capacity{0, 3}},
				{true, capacity{0, 3}, capacity{0, 2}, capacity{2, 2}},
				{true, capacity{2, 2}, capacity{1, 1}, capacity{1, 1}},
				{true, capacity{1, 1}, capacity{0, 0}, capacity{0, 0}},
				{false, capacity{0, 0}, capacity{0, 0}, capacity{0, 0}},
			},
		},
		"on demand: 3 max use, 2 tasks per instance": {
			maxInstances:        3,
			capacityPerInstance: 2,
			maxUses:             3,
			idleCount:           0,
			expectedReservations: []expected{
				{true, capacity{0, 6}, capacity{0, 5}, capacity{1, 5}},
				{true, capacity{1, 5}, capacity{0, 4}, capacity{0, 4}},
				{true, capacity{0, 4}, capacity{0, 3}, capacity{1, 3}},
				{true, capacity{1, 3}, capacity{0, 2}, capacity{0, 2}},
				{true, capacity{0, 2}, capacity{0, 1}, capacity{1, 1}},
				{true, capacity{1, 1}, capacity{0, 0}, capacity{0, 0}},
				{false, capacity{0, 0}, capacity{0, 0}, capacity{0, 0}},
			},
		},
		"on demand: 1 max use, 1 tasks per instance": {
			maxInstances:        3,
			capacityPerInstance: 1,
			maxUses:             1,
			idleCount:           0,
			expectedReservations: []expected{
				{true, capacity{0, 3}, capacity{0, 2}, capacity{0, 2}},
				{true, capacity{0, 2}, capacity{0, 1}, capacity{0, 1}},
				{true, capacity{0, 1}, capacity{0, 0}, capacity{0, 0}},
				{false, capacity{0, 0}, capacity{0, 0}, capacity{0, 0}},
			},
		},
	}

	for tn, tc := range tests {
		t.Run(tn, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()

			group := &dummy.InstanceGroup{MaxSize: tc.maxInstances}

			ts, err := New(ctx, group,
				WithCapacityPerInstance(tc.capacityPerInstance),
				WithMaxUseCount(tc.maxUses),
				WithReservations())
			require.NoError(t, err)

			ts.ConfigureSchedule(Schedule{IdleCount: tc.idleCount, PreemptiveMode: tc.idleCount > 0})

			go configureScaleTransitions(ctx, group)
			waitForIdleCapacity(t, ctx, ts, tc.idleCount, true)

			for idx, e := range tc.expectedReservations {
				key := fmt.Sprintf("acq-%d", idx)

				available, potential := ts.Capacity()
				assert.Equal(t, e.beforeReserve, capacity{available, potential}, "before reserve: %d", idx)

				reservedErr := ts.Reserve(key)
				assert.NotErrorIs(t, reservedErr, ErrNoReservations)

				available, potential = ts.Capacity()
				assert.Equal(t, e.afterReserve, capacity{available, potential}, "after reserve: %d", idx)

				if reservedErr == nil {
					_, err := ts.Acquire(ctx, key)
					if e.success {
						assert.NoError(t, err)
					}
				}

				available, potential = ts.Capacity()
				assert.Equal(t, e.afterAcquire, capacity{available, potential}, "after acquire: %d", idx)
			}
		})
	}
}

func TestPreemptiveReserveAcquireWithReservationThrottling(t *testing.T) {
	type (
		capacity struct {
			available int
			potential int
		}

		expected struct {
			success       bool
			beforeReserve capacity
			afterReserve  capacity
			afterAcquire  capacity
		}
	)

	tests := map[string]struct {
		maxInstances         int
		capacityPerInstance  int
		maxUses              int
		idleCount            int
		expectedReservations []expected
	}{
		"idle scaling: 5 idle, 1 tasks per instance": {
			maxInstances:        10,
			capacityPerInstance: 1,
			idleCount:           5,
			expectedReservations: []expected{
				{true, capacity{5, 10}, capacity{4, 9}, capacity{4, 9}},
				{true, capacity{4, 9}, capacity{3, 8}, capacity{3, 8}},
				{true, capacity{3, 8}, capacity{2, 7}, capacity{2, 7}},
				{true, capacity{2, 7}, capacity{0, 0}, capacity{1, 6}},
				{true, capacity{1, 6}, capacity{0, 0}, capacity{0, 5}},
				{false, capacity{0, 5}, capacity{0, 5}, capacity{0, 5}},
			},
		},
		"idle scaling: 5 idle, 2 tasks per instance": {
			maxInstances:        3,
			capacityPerInstance: 2,
			idleCount:           5,
			expectedReservations: []expected{
				{true, capacity{6, 6}, capacity{5, 5}, capacity{5, 5}},
				{true, capacity{5, 5}, capacity{4, 4}, capacity{4, 4}},
				{true, capacity{4, 4}, capacity{3, 3}, capacity{3, 3}},
				{true, capacity{3, 3}, capacity{0, 0}, capacity{2, 2}},
				{true, capacity{2, 2}, capacity{0, 0}, capacity{1, 1}},
				{true, capacity{1, 1}, capacity{0, 0}, capacity{0, 0}},
				{false, capacity{0, 0}, capacity{0, 0}, capacity{0, 0}},
			},
		},
		"idle scaling: 5 idle, 3 max use, 2 tasks per instance": {
			maxInstances:        3,
			capacityPerInstance: 2,
			maxUses:             3,
			idleCount:           5,
			expectedReservations: []expected{
				{true, capacity{6, 6}, capacity{5, 5}, capacity{5, 5}},
				{true, capacity{5, 5}, capacity{4, 4}, capacity{4, 4}},
				{true, capacity{4, 4}, capacity{3, 3}, capacity{3, 3}},
				{true, capacity{3, 3}, capacity{0, 0}, capacity{2, 2}},
				{true, capacity{2, 2}, capacity{0, 0}, capacity{1, 1}},
				{true, capacity{1, 1}, capacity{0, 0}, capacity{0, 0}},
				{false, capacity{0, 0}, capacity{0, 0}, capacity{0, 0}},
			},
		},
		"idle scaling: 3 idle, 1 max use, 1 tasks per instance": {
			maxInstances:        3,
			capacityPerInstance: 1,
			maxUses:             1,
			idleCount:           3,
			expectedReservations: []expected{
				{true, capacity{3, 3}, capacity{2, 2}, capacity{2, 2}},
				{true, capacity{2, 2}, capacity{0, 0}, capacity{1, 1}},
				{true, capacity{1, 1}, capacity{0, 0}, capacity{0, 0}},
				{false, capacity{0, 0}, capacity{0, 0}, capacity{0, 0}},
			},
		},
		"on demand: 3 tasks per instance": {
			maxInstances:        3,
			capacityPerInstance: 3,
			idleCount:           0,
			expectedReservations: []expected{
				{true, capacity{0, 9}, capacity{0, 8}, capacity{2, 8}},
				{true, capacity{2, 8}, capacity{0, 0}, capacity{1, 7}},
				{true, capacity{1, 7}, capacity{0, 0}, capacity{0, 6}},
				{true, capacity{0, 6}, capacity{0, 5}, capacity{2, 5}},
				{true, capacity{2, 5}, capacity{0, 0}, capacity{1, 4}},
				{true, capacity{1, 4}, capacity{0, 0}, capacity{0, 3}},
				{true, capacity{0, 3}, capacity{0, 2}, capacity{2, 2}},
				{true, capacity{2, 2}, capacity{0, 0}, capacity{1, 1}},
				{true, capacity{1, 1}, capacity{0, 0}, capacity{0, 0}},
				{false, capacity{0, 0}, capacity{0, 0}, capacity{0, 0}},
			},
		},
		"on demand: 3 max use, 2 tasks per instance": {
			maxInstances:        3,
			capacityPerInstance: 2,
			maxUses:             3,
			idleCount:           0,
			expectedReservations: []expected{
				{true, capacity{0, 6}, capacity{0, 5}, capacity{1, 5}},
				{true, capacity{1, 5}, capacity{0, 0}, capacity{0, 4}},
				{true, capacity{0, 4}, capacity{0, 3}, capacity{1, 3}},
				{true, capacity{1, 3}, capacity{0, 0}, capacity{0, 2}},
				{true, capacity{0, 2}, capacity{0, 1}, capacity{1, 1}},
				{true, capacity{1, 1}, capacity{0, 0}, capacity{0, 0}},
				{false, capacity{0, 0}, capacity{0, 0}, capacity{0, 0}},
			},
		},
		"on demand: 1 max use, 1 tasks per instance": {
			maxInstances:        3,
			capacityPerInstance: 1,
			maxUses:             1,
			idleCount:           0,
			expectedReservations: []expected{
				{true, capacity{0, 3}, capacity{0, 2}, capacity{0, 2}},
				{true, capacity{0, 2}, capacity{0, 1}, capacity{0, 1}},
				{true, capacity{0, 1}, capacity{0, 0}, capacity{0, 0}},
				{false, capacity{0, 0}, capacity{0, 0}, capacity{0, 0}},
			},
		},
	}

	for tn, tc := range tests {
		t.Run(tn, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()

			group := &dummy.InstanceGroup{MaxSize: tc.maxInstances}

			ts, err := New(ctx, group,
				WithCapacityPerInstance(tc.capacityPerInstance),
				WithMaxUseCount(tc.maxUses),
				WithReservations(),
				WithReservationThrottling())
			require.NoError(t, err)

			ts.ConfigureSchedule(Schedule{IdleCount: tc.idleCount, PreemptiveMode: tc.idleCount > 0})

			go configureScaleTransitions(ctx, group)
			waitForIdleCapacity(t, ctx, ts, tc.idleCount, true)

			for idx, e := range tc.expectedReservations {
				key := fmt.Sprintf("acq-%d", idx)

				available, potential := ts.Capacity()
				assert.Equal(t, e.beforeReserve, capacity{available, potential}, "before reserve: %d", idx)

				reservedErr := ts.Reserve(key)
				assert.NotErrorIs(t, reservedErr, ErrNoReservations)

				available, potential = ts.Capacity()
				assert.Equal(t, e.afterReserve, capacity{available, potential}, "after reserve: %d", idx)

				if reservedErr == nil {
					_, err := ts.Acquire(ctx, key)
					if e.success {
						assert.NoError(t, err)
					}
				}

				available, potential = ts.Capacity()
				assert.Equal(t, e.afterAcquire, capacity{available, potential}, "after acquire: %d", idx)
			}
		})
	}
}

func TestReservePreemptivePreexisting(t *testing.T) {
	doneCh := make(chan struct{}, 1)
	defer func() { <-doneCh }()

	group := &dummy.InstanceGroup{MaxSize: 1}
	group.AddInstance(provider.StateRunning)
	ts, err := New(t.Context(), group, WithReservations(), WithInstanceUpFunc(func(t Taskscaler, ufi UpFuncInstance) error {
		doneCh <- struct{}{}
		return assert.AnError
	}))
	require.NoError(t, err)
	defer ts.Shutdown(t.Context())

	// In preemptive mode, a running instance, that isn't ready shouldn't be reservable
	ts.ConfigureSchedule(Schedule{IdleCount: 1, PreemptiveMode: true})
	require.Error(t, ts.Reserve("reserve-0"))
}

func TestTransitionIdleCount(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	group := &dummy.InstanceGroup{}

	ts, err := New(ctx, group)
	require.NoError(t, err)

	go configureScaleTransitions(ctx, group)

	last := 0
	for _, idle := range []int{5, 4, 1, 0, 5, 10, 0} {
		scaleUp := idle > last
		last = idle

		ts.ConfigureSchedule(Schedule{IdleCount: idle})
		waitForIdleCapacity(t, ctx, ts, idle, scaleUp)
	}
}

func TestAcquireGetRelease(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	group := &dummy.InstanceGroup{MaxSize: 5}

	ts, err := New(ctx, group, WithUpdateInterval(time.Second), WithUpdateIntervalWhenExpecting(time.Second))
	require.NoError(t, err)

	go configureScaleTransitions(ctx, group)

	require.Nil(t, ts.Get("unknown"))

	acq, err := ts.Acquire(ctx, "hello")
	require.NoError(t, err)

	require.Equal(t, acq, ts.Get("hello"))

	ts.Release("hello")
	require.Nil(t, ts.Get("hello"))
}

func TestAcquireTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	group := &dummy.InstanceGroup{MaxSize: 1}

	ts, err := New(ctx, group, WithUpdateInterval(time.Second), WithUpdateIntervalWhenExpecting(time.Second))
	require.NoError(t, err)

	go configureScaleTransitions(ctx, group)

	_, err = ts.Acquire(ctx, "should-acquire")
	require.NoError(t, err)

	ctx, cancel = context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	_, err = ts.Acquire(ctx, "should-timeout")
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestRemoveAllInstances(t *testing.T) {
	tests := map[string]struct{ active, idle int }{
		"all idle removed":                     {idle: 2},
		"couldn't remove active":               {active: 2},
		"removed idle, couldn't remove active": {idle: 3, active: 1},
	}

	for tn, tc := range tests {
		t.Run(tn, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()

			group := &dummy.InstanceGroup{MaxSize: tc.active + tc.idle}

			buf := new(bytes.Buffer)
			var w io.Writer = buf
			if testing.Verbose() {
				w = io.MultiWriter(w, os.Stdout)
			}

			logger := hclog.New(&hclog.LoggerOptions{
				Output: w,
			})

			defer func() {
				assert.Equal(t, tc.active, strings.Count(buf.String(), "instance couldn't be removed"), "couldn't remove active")
				assert.Equal(t, tc.idle, strings.Count(buf.String(), "instance removed"), "remove idle")
				assert.Contains(t, buf.String(), "taskscaler's shutdown completed")
			}()

			ts, err := New(ctx, group, WithUpdateInterval(time.Second), WithUpdateIntervalWhenExpecting(time.Second), WithDeleteInstancesOnShutdown(), WithLogger(logger))
			require.NoError(t, err)

			go configureScaleTransitions(ctx, group)

			ts.ConfigureSchedule(Schedule{IdleCount: tc.idle})

			waitForIdleCapacity(t, ctx, ts, tc.idle, true)

			for i := 0; i < tc.active; i++ {
				_, err = ts.Acquire(ctx, fmt.Sprintf("active-%d", i))
				assert.NoError(t, err)
			}

			ts.Shutdown(ctx)
		})
	}
}

func TestWithMetricsCollection(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	group := &dummy.InstanceGroup{MaxSize: 20}

	buf := new(bytes.Buffer)
	var w io.Writer = buf
	if testing.Verbose() {
		w = io.MultiWriter(w, os.Stdout)
	}

	logger := hclog.New(&hclog.LoggerOptions{
		Output: w,
	})

	tsMetrics := taskscalermetrics.NewCollector(t)

	maxN := func(max int) any {
		return mock.MatchedBy(func(n int) bool {
			return n >= 0 && n <= max
		})
	}

	tsMetrics.EXPECT().MaxUseCountSet(0)
	tsMetrics.EXPECT().MaxTasksPerInstanceSet(1)
	tsMetrics.EXPECT().TasksCountSet(mock.Anything, maxN(2))
	tsMetrics.EXPECT().TaskOperationInc(mock.Anything)
	tsMetrics.EXPECT().DesiredInstancesSet(maxN(4))
	tsMetrics.EXPECT().ScaleOperationInc("up")
	tsMetrics.EXPECT().TaskInstanceReadinessTimeObserve(mock.Anything)

	ts, err := New(
		ctx,
		group,
		WithUpdateInterval(time.Second),
		WithUpdateIntervalWhenExpecting(time.Second),
		WithLogger(logger),
		WithMetricsCollector(tsMetrics),
	)
	require.NoError(t, err)
	defer ts.Shutdown(ctx)

	go configureScaleTransitions(ctx, group)

	ts.ConfigureSchedule(Schedule{IdleCount: 2})
	waitForIdleCapacity(t, ctx, ts, 2, true)

	for i := 0; i < 2; i++ {
		_, err = ts.Acquire(ctx, fmt.Sprintf("instance-%d", i))
		assert.NoError(t, err)
	}
}

func TestStableInstances(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()

	const (
		stableInstances     = 2
		capacityPerInstance = 2
		workers             = stableInstances * capacityPerInstance * 2
	)

	group := &dummy.InstanceGroup{MaxSize: stableInstances}

	buf := new(bytes.Buffer)
	var w io.Writer = buf
	if testing.Verbose() {
		w = io.MultiWriter(w, os.Stdout)
	}

	logger := hclog.New(&hclog.LoggerOptions{
		Output: w,
	})

	ts, err := New(ctx, group, WithUpdateInterval(time.Second), WithUpdateIntervalWhenExpecting(time.Second), WithLogger(logger), WithCapacityPerInstance(capacityPerInstance))
	require.NoError(t, err)
	defer ts.Shutdown(ctx)

	go configureScaleTransitions(ctx, group)

	ts.ConfigureSchedule(Schedule{IdleCount: stableInstances, IdleTime: 2 * time.Minute})

	waitForIdleCapacity(t, ctx, ts, stableInstances, true)

	limit := make(chan struct{}, workers)
	for i := 0; i < workers; i++ {
		limit <- struct{}{}
	}

	// for 30 seconds, constantly acquire and release as much as we can
	var (
		unique = make(map[string]struct{})
		mu     = new(sync.Mutex)
		until  = time.Now().Add(30 * time.Second)
	)
	for i := 0; time.Now().Before(until); i++ {
		<-limit

		go func(key string) {
			acq, err := ts.Acquire(ctx, key)
			require.NoError(t, err)

			// wait 3 seconds before releasing the hold on the slot
			time.Sleep(3 * time.Second)
			ts.Release(key)

			t.Logf("acquired and released %s", key)

			mu.Lock()
			unique[acq.InstanceID()] = struct{}{}
			mu.Unlock()

			limit <- struct{}{}
		}(fmt.Sprintf("job-%d", i))
	}

	for i := 0; i < workers; i++ {
		<-limit
	}

	// for 30 seconds, don't do anything
	time.Sleep(30 * time.Second)

	mu.Lock()
	defer mu.Unlock()

	// the expectation is that even though we tried to acquire beyond the capacity we're configured for,
	// we didn't exceed the max instances allowed and the idle scale rule didn't scale up nor down during
	// moments of activity and inactivity
	assert.Equal(t, stableInstances, len(unique))
	assert.Equal(t, stableInstances, len(group.List()))
	assert.Equal(t, stableInstances, strings.Count(buf.String(), "instance discovery:"), "instance discovery")
}

func TestPotentialCapacityWithOutOfBandScaling(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()

	group := &dummy.InstanceGroup{MaxSize: 5}

	buf := new(bytes.Buffer)
	var w io.Writer = buf
	if testing.Verbose() {
		w = io.MultiWriter(w, os.Stdout)
	}

	logger := hclog.New(&hclog.LoggerOptions{
		Output: w,
	})

	ts, err := New(ctx, group,
		WithUpdateInterval(time.Second),
		WithUpdateIntervalWhenExpecting(time.Second),
		WithMaxUseCount(1),
		WithReservations(),
		WithLogger(logger))
	require.NoError(t, err)
	defer ts.Shutdown(ctx)

	ts.ConfigureSchedule(Schedule{IdleTime: time.Minute})

	go configureScaleTransitions(ctx, group)

	// keep calling Capacity() which should log an error if there's a
	// regression with the potential calc
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			default:
				ts.Capacity()
				time.Sleep(5 * time.Millisecond)
			}
		}
	}()

	var release []string
	acquire := func() {
		key := fmt.Sprintf("key-%d", rand.Int63())

		require.NoError(t, ts.Reserve(key))
		_, err := ts.Acquire(ctx, key)
		require.NoError(t, err)

		release = append(release, key)
	}

	// acquire
	for i := 0; i < 5; i++ {
		acquire()
	}

	// flood with out-of-band instances
	for i := 0; i < 50; i++ {
		group.AddInstance(provider.StateRunning)
	}

	waitForIdleCapacity(t, ctx, ts, 50, true)

	// acquire
	for i := 0; i < 10; i++ {
		acquire()
	}

	// remove all instances out of band
	for _, instance := range group.List() {
		group.RemoveInstance(instance.ID)

		ts.Capacity()
	}

	waitForIdleCapacity(t, ctx, ts, 0, false)

	// wait 10 seconds before releasing and shutting down
	time.Sleep(10 * time.Second)
	for _, key := range release {
		ts.Release(key)
	}
	ts.Shutdown(ctx)

	require.NotContains(t, buf.String(), "capacity potential below zero")
}

func TestAcquireWithStorage(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	group := &dummy.InstanceGroup{MaxSize: 5}

	dir := t.TempDir()
	store, err := storage.NewFileStorage(dir)
	require.NoError(t, err)

	ts, err := New(ctx, group, WithUpdateInterval(time.Second), WithUpdateIntervalWhenExpecting(time.Second), WithStorage(store), WithMaxUseCount(1))
	require.NoError(t, err)

	go configureScaleTransitions(ctx, group)

	require.Nil(t, ts.Get("unknown"))

	acq1, err := ts.Acquire(ctx, "instance-1")
	require.NoError(t, err)

	acq2, err := ts.Acquire(ctx, "instance-2")
	require.NoError(t, err)

	require.Equal(t, acq1, ts.Get("instance-1"))
	require.Equal(t, acq2, ts.Get("instance-2"))

	// check instance state is created and valid
	check := func() {
		require.Eventually(t, func() bool {
			entries, err := os.ReadDir(filepath.Join(dir, "instances"))
			require.NoError(t, err)
			if len(entries) != 2 {
				return false
			}

			instances := group.List()
			if len(instances) != 2 {
				return false
			}

			state, err := store.Load()
			require.NoError(t, err)
			require.Equal(t, 2, len(state.Instances))

			require.NotEqual(t, state.Instances[0].ID, state.Instances[1].ID)

			return state.Instances[0].UsedCount == 1 && state.Instances[1].UsedCount == 1
		}, 10*time.Second, time.Second)
	}

	check()

	shutdownCtx, shutdownCancel := context.WithTimeout(ctx, time.Millisecond)
	defer shutdownCancel()
	ts.Shutdown(shutdownCtx)

	// re-recreate taskscaler
	ts, err = New(ctx, group, WithUpdateInterval(time.Second), WithUpdateIntervalWhenExpecting(time.Second), WithStorage(store), WithMaxUseCount(1))
	require.NoError(t, err)

	check()

	ts.Release("instance-1")
	require.Nil(t, ts.Get("instance-1"))

	ts.Release("instance-2")
	require.Nil(t, ts.Get("instance-2"))

	// ensure instance state is removed
	require.Eventually(t, func() bool {
		entries, err := os.ReadDir(filepath.Join(dir, "instances"))
		require.NoError(t, err)
		return len(entries) == 0
	}, 10*time.Second, time.Second)
}

func TestHasCapability(t *testing.T) {
	t.Run("with capability", func(t *testing.T) {
		group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
		ts, err := New(t.Context(), group, WithCapacityPerInstance(1))
		require.NoError(t, err)
		defer ts.Shutdown(t.Context())
		assert.True(t, ts.HasCapability(provider.CapabilitySuspendResume))
	})

	t.Run("without capability", func(t *testing.T) {
		group := &dummy.InstanceGroup{MaxSize: 1}
		ts, err := New(t.Context(), group, WithCapacityPerInstance(1))
		require.NoError(t, err)
		defer ts.Shutdown(t.Context())
		assert.False(t, ts.HasCapability(provider.CapabilitySuspendResume))
	})
}

func TestSuspendWithoutCapability(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: false}
	ts, err := New(ctx, group,
		WithCapacityPerInstance(1),
		WithMaxInstances(1),
		WithUpdateInterval(time.Second),
		WithUpdateIntervalWhenExpecting(time.Second),
	)
	require.NoError(t, err)
	defer ts.Shutdown(t.Context())

	ts.ConfigureSchedule(Schedule{IdleCount: 1})

	go configureScaleTransitions(ctx, group)
	waitForIdleCapacity(t, ctx, ts, 1, true)

	key := "test-no-cap"
	acq, err := ts.Acquire(ctx, key)
	require.NoError(t, err)
	require.NotNil(t, acq)

	err = ts.Suspend(key)
	require.ErrorIs(t, err, provider.ErrSuspendResumeNotSupported)

	require.NotNil(t, ts.Get(key))
	ts.Release(key)
}

func TestSuspendNotFound(t *testing.T) {
	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	ts, err := New(t.Context(), group, WithCapacityPerInstance(1))
	require.NoError(t, err)
	defer ts.Shutdown(t.Context())

	err = ts.Suspend("nonexistent")
	require.EqualError(t, err, `acquisition "nonexistent" not found`)
}

func TestSuspendedSlotNotAvailableForReservation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	ts, err := New(ctx, group,
		WithCapacityPerInstance(1),
		WithMaxInstances(1),
		WithReservations(),
		WithUpdateInterval(time.Second),
		WithUpdateIntervalWhenExpecting(time.Second),
	)
	require.NoError(t, err)
	defer ts.Shutdown(t.Context())

	ts.ConfigureSchedule(Schedule{IdleCount: 1, PreemptiveMode: true})

	go configureScaleTransitions(ctx, group)
	waitForIdleCapacity(t, ctx, ts, 1, true)

	key1 := "acq-1"
	err = ts.Reserve(key1)
	require.NoError(t, err)
	_, err = ts.Acquire(ctx, key1)
	require.NoError(t, err)

	err = ts.Suspend(key1)
	require.NoError(t, err)

	// Try to reserve another slot -- should fail (no capacity, slot is suspended not free)
	key2 := "acq-2"
	err = ts.Reserve(key2)
	require.ErrorIs(t, err, ErrNoCapacity)
}

func TestSuspendDefersCloudStopUntilLastActiveSlot(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	ts, err := New(ctx, group,
		WithCapacityPerInstance(2),
		WithMaxInstances(1),
		WithUpdateInterval(100*time.Millisecond),
		WithUpdateIntervalWhenExpecting(100*time.Millisecond),
	)
	require.NoError(t, err)
	defer ts.Shutdown(t.Context())

	ts.ConfigureSchedule(Schedule{IdleCount: 2})
	go configureScaleTransitions(ctx, group)
	waitForIdleCapacity(t, ctx, ts, 2, true)

	acq1, err := ts.Acquire(ctx, "key-1")
	require.NoError(t, err)
	acq2, err := ts.Acquire(ctx, "key-2")
	require.NoError(t, err)
	require.Equal(t, acq1.InstanceID(), acq2.InstanceID())

	err = ts.Suspend("key-1")
	require.NoError(t, err)

	tsi := ts.(*taskscaler)
	inst := tsi.instances.Get(acq1.InstanceID())
	require.NotNil(t, inst)
	require.Never(t, func() bool {
		return fleetingInstanceState(t, tsi.provisioner, acq1.InstanceID()) == provider.StateSuspended
	}, 500*time.Millisecond, 50*time.Millisecond, "instance should remain running while key-2 is active")

	// Release key-2 -- triggers cloud suspend since only suspended slots remain
	ts.Release("key-2")

	require.Eventually(t, func() bool {
		return fleetingInstanceState(t, tsi.provisioner, acq1.InstanceID()) == provider.StateSuspended
	}, 10*time.Second, 100*time.Millisecond, "instance should eventually be suspended after last active acquisition is released")
}

func TestSuspendStateRestoredAfterRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	dir := t.TempDir()
	store, err := storage.NewFileStorage(dir)
	require.NoError(t, err)

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	ts, err := New(ctx, group,
		WithCapacityPerInstance(1),
		WithMaxInstances(1),
		WithStorage(store),
		WithUpdateInterval(100*time.Millisecond),
		WithUpdateIntervalWhenExpecting(100*time.Millisecond),
	)
	require.NoError(t, err)

	ts.ConfigureSchedule(Schedule{IdleCount: 1})
	go configureScaleTransitions(ctx, group)
	waitForIdleCapacity(t, ctx, ts, 1, true)

	acq, err := ts.Acquire(ctx, "persist-key")
	require.NoError(t, err)
	instanceID := acq.InstanceID()

	err = ts.Suspend("persist-key")
	require.NoError(t, err)

	// Wait for storage to commit the suspended state
	require.Eventually(t, func() bool {
		state, err := store.Load()
		if err != nil {
			return false
		}
		for _, inst := range state.Instances {
			if inst.ID == instanceID {
				for _, sa := range inst.Slots {
					if !sa.Suspended {
						continue
					}
					key := sa.Key
					if key == "persist-key" {
						return true
					}
				}
			}
		}
		return false
	}, 10*time.Second, 100*time.Millisecond, "suspended slot should be persisted")

	shutdownCtx, shutdownCancel := context.WithTimeout(ctx, time.Second)
	defer shutdownCancel()
	ts.Shutdown(shutdownCtx)

	// Create a new taskscaler with the same storage
	ts2, err := New(ctx, group,
		WithCapacityPerInstance(1),
		WithMaxInstances(1),
		WithStorage(store),
		WithUpdateInterval(100*time.Millisecond),
		WithUpdateIntervalWhenExpecting(100*time.Millisecond),
	)
	require.NoError(t, err)
	defer ts2.Shutdown(t.Context())

	// The acquisition should be restored from persisted state and slot should be suspended
	tsi2 := ts2.(*taskscaler)
	tsi2.mu.Lock()
	acqRestored, exists := tsi2.acquisitions["persist-key"]
	tsi2.mu.Unlock()
	require.True(t, exists, "acquisition should be restored from storage after restart")

	instRestored := tsi2.instances.Get(acqRestored.instanceID)
	require.NotNil(t, instRestored, "instance should be present after restart")
	assert.True(t, instRestored.IsSlotSuspended(acqRestored.slot), "restored slot should be suspended")
}

func TestReleaseNoOpForSuspendedKey(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	ts, err := New(ctx, group,
		WithCapacityPerInstance(1),
		WithMaxInstances(1),
		WithUpdateInterval(100*time.Millisecond),
		WithUpdateIntervalWhenExpecting(100*time.Millisecond),
	)
	require.NoError(t, err)
	defer ts.Shutdown(t.Context())

	ts.ConfigureSchedule(Schedule{IdleCount: 1})
	go configureScaleTransitions(ctx, group)
	waitForIdleCapacity(t, ctx, ts, 1, true)

	_, err = ts.Acquire(ctx, "key-1")
	require.NoError(t, err)

	err = ts.Suspend("key-1")
	require.NoError(t, err)

	ts.Release("key-1")

	// Verify the acquisition is still there
	tsi := ts.(*taskscaler)
	tsi.mu.Lock()
	acqAfterRelease, exists := tsi.acquisitions["key-1"]
	tsi.mu.Unlock()
	require.True(t, exists, "acquisition should still exist after Release call on suspended key")

	instAfterRelease := tsi.instances.Get(acqAfterRelease.instanceID)
	require.NotNil(t, instAfterRelease, "instance should still be present after Release call on suspended key")
	assert.True(t, instAfterRelease.IsSlotSuspended(acqAfterRelease.slot), "slot should still be suspended")
}

func TestResumeWithoutCapability(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: false}
	ts, err := New(ctx, group,
		WithCapacityPerInstance(1),
		WithMaxInstances(1),
		WithUpdateInterval(time.Second),
		WithUpdateIntervalWhenExpecting(time.Second),
	)
	require.NoError(t, err)
	defer ts.Shutdown(t.Context())

	ts.ConfigureSchedule(Schedule{IdleCount: 1})

	go configureScaleTransitions(ctx, group)
	waitForIdleCapacity(t, ctx, ts, 1, true)

	key := "test-no-cap-resume"
	acq, err := ts.Acquire(ctx, key)
	require.NoError(t, err)
	require.NotNil(t, acq)

	_, err = ts.Resume(ctx, key)
	require.ErrorIs(t, err, provider.ErrSuspendResumeNotSupported)

	require.NotNil(t, ts.Get(key))
	ts.Release(key)
}

func TestResumeNotFound(t *testing.T) {
	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	ts, err := New(t.Context(), group, WithCapacityPerInstance(1))
	require.NoError(t, err)
	defer ts.Shutdown(t.Context())

	_, err = ts.Resume(t.Context(), "nonexistent")
	require.EqualError(t, err, `acquisition "nonexistent" not found`)
}

func TestResumeSkipsCloudResumeWhenInstanceRunning(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	ts, err := New(ctx, group,
		WithCapacityPerInstance(2),
		WithMaxInstances(1),
		WithUpdateInterval(100*time.Millisecond),
		WithUpdateIntervalWhenExpecting(100*time.Millisecond),
	)
	require.NoError(t, err)
	defer ts.Shutdown(t.Context())

	ts.ConfigureSchedule(Schedule{IdleCount: 2})
	go configureScaleTransitions(ctx, group)
	waitForIdleCapacity(t, ctx, ts, 2, true)

	acq1, err := ts.Acquire(ctx, "key-1")
	require.NoError(t, err)
	_, err = ts.Acquire(ctx, "key-2")
	require.NoError(t, err)

	err = ts.Suspend("key-1")
	require.NoError(t, err)

	tsi := ts.(*taskscaler)
	require.Never(t, func() bool {
		return fleetingInstanceState(t, tsi.provisioner, acq1.InstanceID()) == provider.StateSuspended
	}, 500*time.Millisecond, 50*time.Millisecond, "instance should stay running while key-2 is active")

	resumed, err := ts.Resume(ctx, "key-1")
	require.NoError(t, err)
	require.NotNil(t, resumed)
	assert.Equal(t, acq1.InstanceID(), resumed.InstanceID())

	require.Zero(t, group.CallCount("Resume"), "cloud resume should not be called when instance is still running")

	ts.Release("key-1")
	ts.Release("key-2")
}

func TestResumeTriggersCloudResumeWhenInstanceStopped(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	ts, err := New(ctx, group,
		WithCapacityPerInstance(1),
		WithMaxInstances(1),
		WithUpdateInterval(100*time.Millisecond),
		WithUpdateIntervalWhenExpecting(100*time.Millisecond),
	)
	require.NoError(t, err)
	defer ts.Shutdown(t.Context())

	ts.ConfigureSchedule(Schedule{IdleCount: 1})
	go configureScaleTransitions(ctx, group)
	waitForIdleCapacity(t, ctx, ts, 1, true)

	acq, err := ts.Acquire(ctx, "key-1")
	require.NoError(t, err)
	instanceID := acq.InstanceID()

	err = ts.Suspend("key-1")
	require.NoError(t, err)

	// Wait for the instance to actually reach StateSuspended since the only slot is suspended
	tsi := ts.(*taskscaler)
	inst := tsi.instances.Get(instanceID)
	require.NotNil(t, inst)
	require.Eventually(t, func() bool {
		return fleetingInstanceState(t, tsi.provisioner, instanceID) == provider.StateSuspended
	}, 10*time.Second, 100*time.Millisecond, "instance should reach StateSuspended")

	resumed, err := ts.Resume(ctx, "key-1")
	require.NoError(t, err)
	require.NotNil(t, resumed)
	assert.Equal(t, instanceID, resumed.InstanceID())

	require.Equal(t, int64(1), group.CallCount("Resume"), "cloud resume should be called exactly once when instance is stopped")

	ts.Release("key-1")

	// Verify the instance is still usable after resume+release -- a new
	// acquisition should succeed on the same instance.
	acq2, err := ts.Acquire(ctx, "key-reuse")
	require.NoError(t, err, "should be able to acquire on the resumed instance")
	require.NotNil(t, acq2)
	assert.Equal(t, instanceID, acq2.InstanceID(), "new acquisition should land on the same instance")
	ts.Release("key-reuse")
}

func TestResumeContextCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	ts, err := New(ctx, group,
		WithCapacityPerInstance(1),
		WithMaxInstances(1),
		WithUpdateInterval(100*time.Millisecond),
		WithUpdateIntervalWhenExpecting(100*time.Millisecond),
	)
	require.NoError(t, err)
	defer ts.Shutdown(t.Context())

	ts.ConfigureSchedule(Schedule{IdleCount: 1})
	go configureScaleTransitions(ctx, group)
	waitForIdleCapacity(t, ctx, ts, 1, true)

	acq, err := ts.Acquire(ctx, "key-1")
	require.NoError(t, err)
	instanceID := acq.InstanceID()

	err = ts.Suspend("key-1")
	require.NoError(t, err)

	tsi := ts.(*taskscaler)
	inst := tsi.instances.Get(instanceID)
	require.NotNil(t, inst)
	require.Eventually(t, func() bool {
		return fleetingInstanceState(t, tsi.provisioner, instanceID) == provider.StateSuspended
	}, 10*time.Second, 100*time.Millisecond)

	// Try to resume with an already-cancelled context
	cancelledCtx, cancelFn := context.WithCancel(ctx)
	cancelFn() // cancel immediately

	_, err = ts.Resume(cancelledCtx, "key-1")
	require.ErrorIs(t, err, context.Canceled)

	// The acquisition should still exist and the slot should still be suspended (retryable)
	tsi.mu.Lock()
	_, exists := tsi.acquisitions["key-1"]
	tsi.mu.Unlock()
	assert.True(t, exists, "acquisition should still exist after failed resume")
	assert.True(t, inst.IsSlotSuspended(0), "slot should still be suspended after failed resume")
}

func TestResumeFailuresAreRetryable(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	dir := t.TempDir()
	inner, err := storage.NewFileStorage(dir)
	require.NoError(t, err)
	store := &toggleableStorage{inner: inner}

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	ts, err := New(ctx, group,
		WithCapacityPerInstance(1),
		WithMaxInstances(1),
		WithStorage(store),
		WithUpdateInterval(100*time.Millisecond),
		WithUpdateIntervalWhenExpecting(100*time.Millisecond),
		WithSuspendRetryInterval(100*time.Millisecond),
	)
	require.NoError(t, err)
	defer ts.Shutdown(t.Context())

	ts.ConfigureSchedule(Schedule{IdleCount: 1})
	go configureScaleTransitions(ctx, group)
	waitForIdleCapacity(t, ctx, ts, 1, true)

	acq, err := ts.Acquire(ctx, "key-1")
	require.NoError(t, err)
	instanceID := acq.InstanceID()

	require.NoError(t, ts.Suspend("key-1"))

	tsi := ts.(*taskscaler)
	require.Eventually(t, func() bool {
		return fleetingInstanceState(t, tsi.provisioner, instanceID) == provider.StateSuspended
	}, 10*time.Second, 50*time.Millisecond, "precondition: VM not cloud-suspended")

	// Phase 1: the singleflight callback runs in a detached goroutine, so
	// we wait for Suspend == 2 - the downstream signal that its failure
	// path re-armed needsCloudResume.
	cancelledCtx, cancelFn := context.WithCancel(ctx)
	cancelFn()
	_, err = ts.Resume(cancelledCtx, "key-1")
	require.ErrorIs(t, err, context.Canceled)
	require.Eventually(t, func() bool {
		return group.CallCount("Suspend") == 2
	}, 1*time.Second, 50*time.Millisecond, "Phase 1 re-suspend cycle did not complete")
	require.Equal(t, int64(1), group.CallCount("Resume"),
		"Phase 1 should have hit the provider exactly once")

	// Phase 2: slot-commit failure (toggleable storage predicate fires on the slot-unsuspend commit).
	inst := tsi.instances.Get(instanceID)
	require.NotNil(t, inst)

	// Resume writes to storage several times. Fail only the write where slot 0
	// has just flipped to Suspended=false; earlier writes still show Suspended=true.
	failOnResumeCommit := func(st storage.InstanceState) bool {
		sa, ok := st.Slots[0]
		return ok && sa.Key == "key-1" && !sa.Suspended
	}
	store.failIf.Store(&failOnResumeCommit)

	_, err = ts.Resume(ctx, "key-1")
	require.Error(t, err)
	require.Contains(t, err.Error(), "failed to restore slot", "wrong error; storage predicate may have matched a different commit")
	require.Nil(t, store.failIf.Load(), "storage predicate never fired")

	require.True(t, inst.IsSlotSuspended(0), "slot-state rollback failed")
	require.Eventually(t, func() bool {
		return group.CallCount("Suspend") == 3
	}, 1*time.Second, 50*time.Millisecond, "Phase 2 re-suspend cycle did not complete")
	require.Equal(t, int64(2), group.CallCount("Resume"),
		"Phase 2 should have hit the provider exactly once")

	// Phase 3: clean retry must succeed.
	_, err = ts.Resume(ctx, "key-1")
	require.NoError(t, err)
	require.Equal(t, int64(3), group.CallCount("Resume"),
		"Phase 3 should have hit the provider exactly once")

	ts.Release("key-1")
}

func TestResumeWaitsForSuspendToCompleteBeforeResuming(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	ts, err := New(ctx, group,
		WithCapacityPerInstance(1),
		WithMaxInstances(1),
		WithUpdateInterval(100*time.Millisecond),
		WithUpdateIntervalWhenExpecting(100*time.Millisecond),
	)
	require.NoError(t, err)
	defer ts.Shutdown(t.Context())

	ts.ConfigureSchedule(Schedule{IdleCount: 1})
	go configureScaleTransitions(ctx, group)
	waitForIdleCapacity(t, ctx, ts, 1, true)

	acq, err := ts.Acquire(ctx, "key-1")
	require.NoError(t, err)
	instanceID := acq.InstanceID()

	err = ts.Suspend("key-1")
	require.NoError(t, err)

	// Force instance into StateSuspending (simulating mid-stop)
	instances := group.List()
	require.NotEmpty(t, instances)
	group.SetInstanceState(instances[0].ID, provider.StateSuspending)

	resumeDone := make(chan error, 1)
	var resumed Acquisition
	go func() {
		var err error
		resumed, err = ts.Resume(ctx, "key-1")
		resumeDone <- err
	}()

	// Resume should be blocked waiting for the suspend to finish.
	select {
	case <-resumeDone:
		t.Fatal("Resume returned before suspend completed; it didn't wait")
	case <-ctx.Done():
		t.Fatal("test context cancelled during probe:", ctx.Err())
	case <-time.After(100 * time.Millisecond):
	}

	// Complete the suspend; Resume should unblock.
	group.SetInstanceState(instances[0].ID, provider.StateSuspended)

	select {
	case err := <-resumeDone:
		require.NoError(t, err)
	case <-ctx.Done():
		t.Fatal("test context cancelled:", ctx.Err())
	case <-time.After(500 * time.Millisecond):
		t.Fatal("Resume did not return after suspend completed")
	}

	require.NotNil(t, resumed)
	assert.Equal(t, instanceID, resumed.InstanceID())

	ts.Release("key-1")
}

func TestResumeConcurrentCallsOnlyOneSucceeds(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	ts, err := New(ctx, group,
		WithCapacityPerInstance(1),
		WithMaxInstances(1),
		WithUpdateInterval(100*time.Millisecond),
		WithUpdateIntervalWhenExpecting(100*time.Millisecond),
	)
	require.NoError(t, err)
	defer ts.Shutdown(t.Context())

	ts.ConfigureSchedule(Schedule{IdleCount: 1})
	go configureScaleTransitions(ctx, group)
	waitForIdleCapacity(t, ctx, ts, 1, true)

	key := "concurrent-resume"
	acq, err := ts.Acquire(ctx, key)
	require.NoError(t, err)
	require.NotNil(t, acq)

	err = ts.Suspend(key)
	require.NoError(t, err)

	// Two concurrent Resumes on the same key: exactly one wins, and the
	// loser fails because the winner already claimed the slot.
	var wg sync.WaitGroup
	results := make(chan error, 2)
	start := make(chan struct{})
	for range 2 {
		wg.Go(func() {
			<-start
			_, err := ts.Resume(ctx, key)
			results <- err
		})
	}
	close(start)
	wg.Wait()
	close(results)

	var successes int
	var losingErrs []error
	for err := range results {
		if err == nil {
			successes++
			continue
		}
		losingErrs = append(losingErrs, err)
	}
	require.Equal(t, 1, successes, "exactly one Resume should succeed")
	require.Len(t, losingErrs, 1, "exactly one Resume should fail")

	require.ErrorContains(t, losingErrs[0], "slot 0 not suspended",
		"losing Resume should report that the winner already unsuspended the slot")

	ts.Release(key)
}

func TestResumeFailsOnExternalTermination(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	ts, err := New(ctx, group,
		WithCapacityPerInstance(1),
		WithMaxInstances(1),
		WithUpdateInterval(100*time.Millisecond),
		WithUpdateIntervalWhenExpecting(100*time.Millisecond),
	)
	require.NoError(t, err)
	defer ts.Shutdown(t.Context())

	ts.ConfigureSchedule(Schedule{IdleCount: 1})
	go configureScaleTransitions(ctx, group)
	waitForIdleCapacity(t, ctx, ts, 1, true)

	acq, err := ts.Acquire(ctx, "key-removed")
	require.NoError(t, err)
	instanceID := acq.InstanceID()

	err = ts.Suspend("key-removed")
	require.NoError(t, err)

	tsi := ts.(*taskscaler)
	inst := tsi.instances.Get(instanceID)
	require.NotNil(t, inst)
	require.Eventually(t, func() bool {
		return fleetingInstanceState(t, tsi.provisioner, instanceID) == provider.StateSuspended
	}, 10*time.Second, 100*time.Millisecond, "instance should reach StateSuspended")

	// Simulate external termination (e.g. spot reclamation).
	group.SetInstanceState(instanceID, provider.StateDeleted)

	require.Eventually(t, func() bool {
		return tsi.instances.Get(instanceID) == nil
	}, 10*time.Second, 100*time.Millisecond, "instance should be removed from taskscaler list")

	tsi.mu.Lock()
	_, exists := tsi.acquisitions["key-removed"]
	tsi.mu.Unlock()
	assert.False(t, exists, "acquisition should be cleaned up when instance is removed")

	_, err = ts.Resume(ctx, "key-removed")
	require.EqualError(t, err, `acquisition "key-removed" not found`)
}

func TestResumeWaitsForCloudResumeToComplete(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	// Use AsyncTransitions so that Resume sets the instance to StateResuming
	// and requires CompleteTransition to reach StateRunning.
	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true, AsyncTransitions: true}
	ts, err := New(ctx, group,
		WithCapacityPerInstance(1),
		WithMaxInstances(1),
		WithUpdateInterval(100*time.Millisecond),
		WithUpdateIntervalWhenExpecting(100*time.Millisecond),
	)
	require.NoError(t, err)
	defer ts.Shutdown(t.Context())

	ts.ConfigureSchedule(Schedule{IdleCount: 1})

	// Auto-complete all transitions except resume (the focus of this test).
	go func() {
		for ctx.Err() == nil {
			for _, inst := range group.List() {
				if inst.State == provider.StateCreating {
					group.SetInstanceState(inst.ID, provider.StateRunning)
				}
				if inst.State == provider.StateDeleting {
					group.SetInstanceState(inst.ID, provider.StateDeleted)
				}
				if inst.State == provider.StateSuspending {
					group.CompleteTransition(inst.ID)
				}
			}
			time.Sleep(time.Millisecond)
		}
	}()

	waitForIdleCapacity(t, ctx, ts, 1, true)

	acq, err := ts.Acquire(ctx, "async-key")
	require.NoError(t, err)
	instanceID := acq.InstanceID()

	err = ts.Suspend("async-key")
	require.NoError(t, err)

	tsi := ts.(*taskscaler)
	require.Eventually(t, func() bool {
		return fleetingInstanceState(t, tsi.provisioner, instanceID) == provider.StateSuspended
	}, 10*time.Second, 50*time.Millisecond, "instance should reach StateSuspended in fleeting")

	resumeDone := make(chan struct{})
	var resumed Acquisition
	var resumeErr error
	go func() {
		resumed, resumeErr = ts.Resume(ctx, "async-key")
		close(resumeDone)
	}()

	require.Eventually(t, func() bool {
		return getInstanceState(group, instanceID) == provider.StateResuming
	}, 10*time.Second, 50*time.Millisecond, "instance should reach StateResuming")

	group.CompleteTransition(instanceID)
	select {
	case <-resumeDone:
	case <-ctx.Done():
		t.Fatal("test context cancelled:", ctx.Err())
	case <-time.After(500 * time.Millisecond):
		t.Fatal("Resume did not complete after cloud transition")
	}

	require.NoError(t, resumeErr)
	require.NotNil(t, resumed)
	assert.Equal(t, instanceID, resumed.InstanceID())

	ts.Release("async-key")
}

func TestResumeFromPersistedSuspendedState(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	dir := t.TempDir()
	store, err := storage.NewFileStorage(dir)
	require.NoError(t, err)

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	ts, err := New(ctx, group,
		WithCapacityPerInstance(1),
		WithMaxInstances(1),
		WithStorage(store),
		WithUpdateInterval(100*time.Millisecond),
		WithUpdateIntervalWhenExpecting(100*time.Millisecond),
	)
	require.NoError(t, err)

	ts.ConfigureSchedule(Schedule{IdleCount: 1})
	go configureScaleTransitions(ctx, group)
	waitForIdleCapacity(t, ctx, ts, 1, true)

	acq, err := ts.Acquire(ctx, "restart-resume-key")
	require.NoError(t, err)
	instanceID := acq.InstanceID()

	err = ts.Suspend("restart-resume-key")
	require.NoError(t, err)

	tsi := ts.(*taskscaler)
	require.Eventually(t, func() bool {
		return fleetingInstanceState(t, tsi.provisioner, instanceID) == provider.StateSuspended
	}, 10*time.Second, 100*time.Millisecond, "instance should reach StateSuspended")

	shutdownCtx, shutdownCancel := context.WithTimeout(ctx, time.Second)
	defer shutdownCancel()
	ts.Shutdown(shutdownCtx)

	// Create a new taskscaler with the same storage
	ts2, err := New(ctx, group,
		WithCapacityPerInstance(1),
		WithMaxInstances(1),
		WithStorage(store),
		WithUpdateInterval(100*time.Millisecond),
		WithUpdateIntervalWhenExpecting(100*time.Millisecond),
	)
	require.NoError(t, err)
	defer ts2.Shutdown(t.Context())

	go configureScaleTransitions(ctx, group)

	resumed, err := ts2.Resume(ctx, "restart-resume-key")
	require.NoError(t, err)
	require.NotNil(t, resumed)

	assert.Equal(t, provider.StateRunning, getInstanceState(group, instanceID))

	ts2.Release("restart-resume-key")
}

func TestResumeFromPersistedStateWhenInstanceAlreadyRunning(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	dir := t.TempDir()
	store, err := storage.NewFileStorage(dir)
	require.NoError(t, err)

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	ts, err := New(ctx, group,
		WithCapacityPerInstance(1),
		WithMaxInstances(1),
		WithStorage(store),
		WithUpdateInterval(100*time.Millisecond),
		WithUpdateIntervalWhenExpecting(100*time.Millisecond),
	)
	require.NoError(t, err)

	ts.ConfigureSchedule(Schedule{IdleCount: 1})
	go configureScaleTransitions(ctx, group)
	waitForIdleCapacity(t, ctx, ts, 1, true)

	acq, err := ts.Acquire(ctx, "already-running-key")
	require.NoError(t, err)
	instanceID := acq.InstanceID()

	err = ts.Suspend("already-running-key")
	require.NoError(t, err)

	tsi := ts.(*taskscaler)
	require.Eventually(t, func() bool {
		return fleetingInstanceState(t, tsi.provisioner, instanceID) == provider.StateSuspended
	}, 10*time.Second, 100*time.Millisecond, "instance should reach StateSuspended")

	shutdownCtx, shutdownCancel := context.WithTimeout(ctx, time.Second)
	defer shutdownCancel()
	ts.Shutdown(shutdownCtx)

	// Simulate the instance being started externally (e.g. cloud console, auto-recovery)
	// before the new taskscaler starts.
	group.SetInstanceState(instanceID, provider.StateRunning)

	// Create a new taskscaler with the same storage
	ts2, err := New(ctx, group,
		WithCapacityPerInstance(1),
		WithMaxInstances(1),
		WithStorage(store),
		WithUpdateInterval(100*time.Millisecond),
		WithUpdateIntervalWhenExpecting(100*time.Millisecond),
	)
	require.NoError(t, err)
	defer ts2.Shutdown(t.Context())

	go configureScaleTransitions(ctx, group)

	resumed, err := ts2.Resume(ctx, "already-running-key")
	require.NoError(t, err)
	require.NotNil(t, resumed)

	assert.Equal(t, provider.StateRunning, getInstanceState(group, instanceID))

	ts2.Release("already-running-key")
}

func TestShutdownPreservesSuspendedInstances(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	group := &dummy.InstanceGroup{MaxSize: 2, Suspendable: true}
	ts, err := New(ctx, group,
		WithDeleteInstancesOnShutdown(),
		WithCapacityPerInstance(1),
		WithMaxInstances(2),
		WithUpdateInterval(100*time.Millisecond),
		WithUpdateIntervalWhenExpecting(100*time.Millisecond),
	)
	require.NoError(t, err)

	go configureScaleTransitions(ctx, group)
	ts.ConfigureSchedule(Schedule{IdleCount: 2})
	waitForIdleCapacity(t, ctx, ts, 2, true)

	acq1, err := ts.Acquire(ctx, "suspended-key")
	require.NoError(t, err)
	suspendedInstanceID := acq1.InstanceID()

	waitForIdleCapacity(t, ctx, ts, 1, true)

	_, err = ts.Acquire(ctx, "active-key")
	require.NoError(t, err)

	err = ts.Suspend("suspended-key")
	require.NoError(t, err)

	ts.Release("active-key")

	shutdownCtx, shutdownCancel := context.WithTimeout(ctx, 5*time.Second)
	defer shutdownCancel()
	ts.Shutdown(shutdownCtx)

	var remaining []string
	for _, inst := range group.List() {
		if inst.State != provider.StateDeleted {
			remaining = append(remaining, inst.ID)
		}
	}
	require.Len(t, remaining, 1, "exactly one instance should survive shutdown")
	assert.Equal(t, suspendedInstanceID, remaining[0], "the surviving instance should be the suspended one")
}

func TestShutdownDoesNotWaitForSuspendedAcquisitions(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	ts, err := New(ctx, group,
		WithCapacityPerInstance(1),
		WithMaxInstances(1),
		WithUpdateInterval(100*time.Millisecond),
		WithUpdateIntervalWhenExpecting(100*time.Millisecond),
	)
	require.NoError(t, err)

	go configureScaleTransitions(ctx, group)
	ts.ConfigureSchedule(Schedule{IdleCount: 1})
	waitForIdleCapacity(t, ctx, ts, 1, true)

	_, err = ts.Acquire(ctx, "key-1")
	require.NoError(t, err)
	require.NoError(t, ts.Suspend("key-1"))

	// Precondition: exactly one acquisition, and it is suspended.
	tsi := ts.(*taskscaler)
	tsi.mu.Lock()
	require.Len(t, tsi.acquisitions, 1)
	acq := tsi.acquisitions["key-1"]
	tsi.mu.Unlock()
	inst := tsi.instances.Get(acq.instanceID)
	require.NotNil(t, inst)
	require.True(t, inst.IsSlotSuspended(acq.slot))

	// Run Shutdown with context.Background so it can't bail out via a
	// context deadline. If Shutdown correctly skips waiting on the suspended
	// acquisition, it completes. If it erroneously tries to wait for the
	// suspended slot to drain, the wait has no exit and Shutdown hangs --
	// the outer test context will catch that in the select below.
	done := make(chan struct{})
	go func() {
		ts.Shutdown(context.Background())
		close(done)
	}()

	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("Shutdown did not complete; it appears to be waiting on the suspended acquisition")
	}

	// Shutdown's final step calls the plugin's Shutdown method. Observing
	// the call confirms Shutdown walked the whole pipeline, not that it
	// returned early via some unrelated short-circuit.
	require.Equal(t, int64(1), group.CallCount("Shutdown"),
		"fleeting plugin Shutdown should have been called")
}

func TestShutdownWaitsForInFlightResume(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true, AsyncTransitions: true}
	ts, err := New(ctx, group,
		WithCapacityPerInstance(1),
		WithMaxInstances(1),
		WithUpdateInterval(100*time.Millisecond),
		WithUpdateIntervalWhenExpecting(100*time.Millisecond),
	)
	require.NoError(t, err)

	// Auto-complete all transitions except Resuming (the one we control).
	go func() {
		for ctx.Err() == nil {
			for _, inst := range group.List() {
				switch inst.State {
				case provider.StateCreating:
					group.SetInstanceState(inst.ID, provider.StateRunning)
				case provider.StateDeleting:
					group.SetInstanceState(inst.ID, provider.StateDeleted)
				case provider.StateSuspending:
					group.CompleteTransition(inst.ID)
				}
			}
			time.Sleep(time.Millisecond)
		}
	}()

	ts.ConfigureSchedule(Schedule{IdleCount: 1})
	waitForIdleCapacity(t, ctx, ts, 1, true)

	acq, err := ts.Acquire(ctx, "resume-key")
	require.NoError(t, err)
	instanceID := acq.InstanceID()
	require.NoError(t, ts.Suspend("resume-key"))

	tsi := ts.(*taskscaler)
	require.Eventually(t, func() bool {
		return fleetingInstanceState(t, tsi.provisioner, instanceID) == provider.StateSuspended
	}, 10*time.Second, 50*time.Millisecond)

	var resumeErr error
	resumeDone := make(chan struct{})
	go func() {
		_, resumeErr = ts.Resume(ctx, "resume-key")
		close(resumeDone)
	}()

	// Wait until state=Resuming - the cloud call has returned and Resume
	// is now blocked in WaitForState(Running).
	require.Eventually(t, func() bool {
		return getInstanceState(group, instanceID) == provider.StateResuming
	}, 10*time.Second, 50*time.Millisecond, "Resume should reach StateResuming")

	// context.Background so Shutdown must actually complete its teardown
	// to return - a caller timeout would let it bail early and hide bugs.
	shutdownDone := make(chan struct{})
	go func() {
		ts.Shutdown(context.Background())
		close(shutdownDone)
	}()

	select {
	case <-resumeDone:
	case <-ctx.Done():
		t.Fatal("Resume did not unblock after Shutdown:", ctx.Err())
	case <-time.After(5 * time.Second):
		t.Fatal("Resume did not unblock after Shutdown")
	}
	require.Error(t, resumeErr, "Resume should have returned the propagated cancellation error")

	select {
	case <-shutdownDone:
	case <-ctx.Done():
		t.Fatal("Shutdown did not complete:", ctx.Err())
	case <-time.After(5 * time.Second):
		t.Fatal("Shutdown did not complete after Resume drained")
	}

	require.Equal(t, int64(1), group.CallCount("Shutdown"),
		"fleeting plugin Shutdown should have been called")
}

func configureScaleTransitions(ctx context.Context, group *dummy.InstanceGroup) {
	for {
		if ctx.Err() != nil {
			return
		}

		for _, inst := range group.List() {
			if inst.State == provider.StateCreating {
				group.SetInstanceState(inst.ID, provider.StateRunning)
			}

			if inst.State == provider.StateDeleting {
				group.SetInstanceState(inst.ID, provider.StateDeleted)
			}
		}
	}
}

func waitForIdleCapacity(t *testing.T, ctx context.Context, ts Taskscaler, n int, scaleUp bool) {
	t.Helper()

	instances := &ts.(*taskscaler).instances

	for {
		select {
		case <-ctx.Done():
			t.Error(ctx.Err())
			return

		default:
			// we use the instances capacity, which ignores reserved capacity
			slots := instances.Slots()
			if scaleUp {
				if slots.Idle >= n {
					return
				}
			} else {
				if slots.Idle <= n {
					return
				}
			}
			time.Sleep(time.Millisecond)
		}
	}
}

func getInstanceState(group *dummy.InstanceGroup, id string) provider.State {
	for _, inst := range group.List() {
		if inst.ID == id {
			return inst.State
		}
	}
	return ""
}

func fleetingInstanceState(t *testing.T, p *fleeting.Provisioner, id string) provider.State {
	t.Helper()
	for _, inst := range p.Instances() {
		if inst.ID() == id {
			return inst.State()
		}
	}
	t.Fatalf("instance %q not found in provisioner", id)
	return ""
}

// toggleableStorage wraps an inner storage.Storage and accepts a predicate
// that fails the next CommitInstanceState call matching it. The predicate
// is one-shot: it fires at most once and then clears itself.
type toggleableStorage struct {
	inner  storage.Storage
	failIf atomic.Pointer[func(storage.InstanceState) bool]
}

func (s *toggleableStorage) Load() (storage.State, error) {
	return s.inner.Load()
}

func (s *toggleableStorage) DeleteInstanceState(id string) error {
	return s.inner.DeleteInstanceState(id)
}

func (s *toggleableStorage) CommitInstanceState(st storage.InstanceState) error {
	if fn := s.failIf.Load(); fn != nil && (*fn)(st) {
		s.failIf.Store(nil)
		return errors.New("simulated store failure")
	}
	return s.inner.CommitInstanceState(st)
}
