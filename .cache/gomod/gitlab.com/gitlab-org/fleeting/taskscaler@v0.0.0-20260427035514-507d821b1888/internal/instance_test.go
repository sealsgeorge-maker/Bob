package internal

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/go-hclog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"resenje.org/singleflight"

	"gitlab.com/gitlab-org/fleeting/fleeting"
	"gitlab.com/gitlab-org/fleeting/fleeting/provider"
)

func TestCapacity(t *testing.T) {
	tests := []struct {
		name     string
		instance *instanceBuilder
		expected InstanceCapacity
	}{
		{
			name: "5/0 previously used, 2/4 acquired = acquired 2, unavailable 0",
			instance: &instanceBuilder{
				previouslyUsed:      5,
				maxUseCount:         0,
				currentlyAcquired:   2,
				capacityPerInstance: 4,
			},
			expected: InstanceCapacity{Acquired: 2},
		},
		{
			name: "3/5 previously used, 2/2 acquired = acquired 2, unavailable 0",
			instance: &instanceBuilder{
				previouslyUsed:      3,
				maxUseCount:         5,
				currentlyAcquired:   2,
				capacityPerInstance: 2,
			},
			expected: InstanceCapacity{Acquired: 2},
		},
		{
			name: "8/10 previously used, 2/5 acquired = acquired 2, unavailable 3",
			instance: &instanceBuilder{
				previouslyUsed:      8,
				maxUseCount:         10,
				currentlyAcquired:   2,
				capacityPerInstance: 5,
			},
			expected: InstanceCapacity{Acquired: 2, Unavailable: 3},
		},
		{
			name: "5/10 previously used, 2/5 acquired = acquired 2, unavailable 0",
			instance: &instanceBuilder{
				previouslyUsed:      5,
				maxUseCount:         10,
				currentlyAcquired:   2,
				capacityPerInstance: 5,
			},
			expected: InstanceCapacity{Acquired: 2},
		},
		{
			name: "3/10 previously used, 2/5 acquired = acquired 2, unavailable 0",
			instance: &instanceBuilder{
				previouslyUsed:      3,
				maxUseCount:         10,
				currentlyAcquired:   2,
				capacityPerInstance: 5,
			},
			expected: InstanceCapacity{Acquired: 2},
		},
		{
			name: "9/10 previously used, 1/1 acquired = acquired 1, unavailable 9",
			instance: &instanceBuilder{
				previouslyUsed:      9,
				maxUseCount:         1,
				currentlyAcquired:   1,
				capacityPerInstance: 1,
			},
			expected: InstanceCapacity{Acquired: 1, Unavailable: 9},
		},
		{
			name: "1/5 previously used, 1/5 acquired, removing = acquired 1, unavailable 1",
			instance: &instanceBuilder{
				previouslyUsed:      1,
				maxUseCount:         5,
				currentlyAcquired:   1,
				capacityPerInstance: 2,
				removing:            true,
			},
			expected: InstanceCapacity{Acquired: 1, Unavailable: 1},
		},
		{
			name: "1/5 previously used, 0/5 acquired, removing = acquired 0, unavailable 2",
			instance: &instanceBuilder{
				previouslyUsed:      1,
				maxUseCount:         5,
				currentlyAcquired:   0,
				capacityPerInstance: 2,
				removing:            true,
			},
			expected: InstanceCapacity{Unavailable: 2},
		},
		{
			name: "1/5 previously used, 0/5 acquired, deleted = acquired 0, unavailable 0",
			instance: &instanceBuilder{
				previouslyUsed:      1,
				maxUseCount:         5,
				currentlyAcquired:   0,
				capacityPerInstance: 2,
				removing:            true,
				deletedAt:           time.Now(),
			},
			expected: InstanceCapacity{Deleted: true},
		},
		{
			name: "mixed acquired and suspended slots",
			instance: &instanceBuilder{
				capacityPerInstance: 4,
				slots:               map[int]SlotAssignment{0: {Key: "a"}, 1: {Key: "b", Suspended: true}, 2: {Key: "c", Suspended: true}},
			},
			expected: InstanceCapacity{Acquired: 1, Suspended: 2},
		},
		{
			name: "fully suspended instance",
			instance: &instanceBuilder{
				capacityPerInstance: 2,
				slots:               map[int]SlotAssignment{0: {Key: "a", Suspended: true}, 1: {Key: "b", Suspended: true}},
			},
			expected: InstanceCapacity{Suspended: 2},
		},
		{
			name: "max use count nearly reached with suspended slot",
			instance: &instanceBuilder{
				capacityPerInstance: 3,
				maxUseCount:         3,
				previouslyUsed:      3,
				slots: map[int]SlotAssignment{
					0: {Key: "active"},
					1: {Key: "paused", Suspended: true},
				},
			},
			expected: InstanceCapacity{Acquired: 1, Suspended: 1, Unavailable: 1},
		},
		{
			name: "max use count with headroom and suspended slot",
			instance: &instanceBuilder{
				capacityPerInstance: 5,
				maxUseCount:         10,
				previouslyUsed:      8,
				slots: map[int]SlotAssignment{
					0: {Key: "a"},
					1: {Key: "b"},
					2: {Key: "c", Suspended: true},
				},
			},
			expected: InstanceCapacity{Acquired: 2, Suspended: 1},
		},
		{
			name: "fully suspended with max use count reached",
			instance: &instanceBuilder{
				capacityPerInstance: 2,
				maxUseCount:         2,
				previouslyUsed:      2,
				slots: map[int]SlotAssignment{
					0: {Key: "x", Suspended: true},
					1: {Key: "y", Suspended: true},
				},
			},
			expected: InstanceCapacity{Suspended: 2},
		},
		{
			name: "no suspended slots with max use count",
			instance: &instanceBuilder{
				capacityPerInstance: 5,
				maxUseCount:         10,
				previouslyUsed:      8,
				slots: map[int]SlotAssignment{
					0: {Key: "a"},
					1: {Key: "b"},
				},
			},
			expected: InstanceCapacity{Acquired: 2, Unavailable: 1},
		},
		{
			name: "unlimited use count with suspended slots",
			instance: &instanceBuilder{
				capacityPerInstance: 4,
				maxUseCount:         0,
				previouslyUsed:      5,
				slots: map[int]SlotAssignment{
					0: {Key: "a"},
					1: {Key: "b", Suspended: true},
					2: {Key: "c", Suspended: true},
				},
			},
			expected: InstanceCapacity{Acquired: 1, Suspended: 2},
		},
		{
			name: "active slots with max use count producing unavailable",
			instance: &instanceBuilder{
				capacityPerInstance: 5,
				maxUseCount:         10,
				previouslyUsed:      9,
				slots: map[int]SlotAssignment{
					0: {Key: "a"},
					1: {Key: "b"},
					2: {Key: "c"},
				},
			},
			expected: InstanceCapacity{Acquired: 3, Unavailable: 1},
		},
		{
			name: "high max use count with mixed slots",
			instance: &instanceBuilder{
				capacityPerInstance: 5,
				maxUseCount:         20,
				previouslyUsed:      4,
				slots: map[int]SlotAssignment{
					0: {Key: "a"},
					1: {Key: "b", Suspended: true},
					2: {Key: "c", Suspended: true},
				},
			},
			expected: InstanceCapacity{Acquired: 1, Suspended: 2},
		},
		{
			name: "single suspended slot with max use count reached",
			instance: &instanceBuilder{
				capacityPerInstance: 1,
				maxUseCount:         1,
				previouslyUsed:      1,
				slots: map[int]SlotAssignment{
					0: {Key: "only", Suspended: true},
				},
			},
			expected: InstanceCapacity{Suspended: 1},
		},
		{
			name: "remaining uses exactly cover non-suspended slots",
			instance: &instanceBuilder{
				capacityPerInstance: 3,
				maxUseCount:         5,
				previouslyUsed:      4,
				slots: map[int]SlotAssignment{
					0: {Key: "a"},
					1: {Key: "b", Suspended: true},
				},
			},
			expected: InstanceCapacity{Acquired: 1, Suspended: 1},
		},
		{
			name: "remaining uses one short of non-suspended capacity",
			instance: &instanceBuilder{
				capacityPerInstance: 3,
				maxUseCount:         5,
				previouslyUsed:      5,
				slots: map[int]SlotAssignment{
					0: {Key: "a"},
					1: {Key: "b", Suspended: true},
				},
			},
			expected: InstanceCapacity{Acquired: 1, Suspended: 1, Unavailable: 1},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			inst := tc.instance.build()
			assert.Equal(t, tc.expected, inst.Capacity())
		})
	}
}

func TestAcquire(t *testing.T) {
	tests := []struct {
		name       string
		instance   *instanceBuilder
		acquireKey string

		expectAcquireSlot    int
		expectAcquireSuccess bool
	}{
		{
			name: "success",
			instance: &instanceBuilder{
				previouslyUsed:      1,
				maxUseCount:         10,
				currentlyAcquired:   0,
				capacityPerInstance: 2,
				preparing:           false,
				ready:               true,
				removing:            false,
			},
			expectAcquireSuccess: true,
			expectAcquireSlot:    0,
		},
		{
			name: "removing instance",
			instance: &instanceBuilder{
				removing: true,
				ready:    true,
			},
			acquireKey:           "abc",
			expectAcquireSuccess: false,
		},
		{
			name: "unready",
			instance: &instanceBuilder{
				removing: false,
				ready:    false,
			},
			acquireKey:           "abc",
			expectAcquireSuccess: false,
		},
		{
			name: "no available slots",
			instance: &instanceBuilder{
				ready:               true,
				capacityPerInstance: 2,
				currentlyAcquired:   2,
			},
			acquireKey:           "abc",
			expectAcquireSuccess: false,
		},
		{
			name: "last available slot",
			instance: &instanceBuilder{
				ready:               true,
				capacityPerInstance: 2,
				currentlyAcquired:   1,
			},
			acquireKey:           "abc",
			expectAcquireSuccess: true,
			expectAcquireSlot:    1,
		},
		{
			name: "maximum use",
			instance: &instanceBuilder{
				ready:               true,
				capacityPerInstance: 2,
				maxUseCount:         10,
				previouslyUsed:      10,
			},
			acquireKey:           "abc",
			expectAcquireSuccess: false,
		}, {
			name: "last use",
			instance: &instanceBuilder{
				ready:               true,
				capacityPerInstance: 2,
				maxUseCount:         10,
				previouslyUsed:      9,
			},
			acquireKey:           "abc",
			expectAcquireSuccess: true,
			expectAcquireSlot:    0,
		},
		{
			name: "find a slot in the middle",
			instance: &instanceBuilder{
				ready:               true,
				capacityPerInstance: 4,
				maxUseCount:         10,
				// setup the slot scenario
				slots: map[int]SlotAssignment{
					0: {Key: "abc"},
					2: {Key: "def"},
				},
			},
			acquireKey:           "ghi",
			expectAcquireSuccess: true,
			expectAcquireSlot:    1,
		},
		{
			name: "check success",
			instance: &instanceBuilder{
				ready:               true,
				capacityPerInstance: 1,
				maxUseCount:         1,
				heartbeatFn: func(ctx context.Context, ci provider.ConnectInfo) error {
					return nil
				},
			},
			expectAcquireSuccess: true,
		},
		{
			name: "check failure",
			instance: &instanceBuilder{
				ready:               true,
				capacityPerInstance: 1,
				maxUseCount:         1,
				heartbeatFn: func(ctx context.Context, ci provider.ConnectInfo) error {
					return assert.AnError
				},
			},
			expectAcquireSuccess: false,
		},
		{
			name: "acquires at first non-suspended slot",
			instance: &instanceBuilder{
				ready:               true,
				capacityPerInstance: 2,
				slots:               map[int]SlotAssignment{0: {Key: "key-a", Suspended: true}},
			},
			acquireKey:           "new-key",
			expectAcquireSuccess: true,
			expectAcquireSlot:    1,
		},
		{
			name: "blocked when all slots suspended",
			instance: &instanceBuilder{
				ready:               true,
				capacityPerInstance: 2,
				slots: map[int]SlotAssignment{
					0: {Key: "a", Suspended: true},
					1: {Key: "b", Suspended: true},
				},
			},
			acquireKey:           "new-key",
			expectAcquireSuccess: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			instance := tc.instance.build()
			slot, success := instance.Acquire(t.Context(), tc.acquireKey)
			assert.Equal(t, tc.expectAcquireSlot, slot)
			assert.Equal(t, tc.expectAcquireSuccess, success)
		})
	}
}

func TestAcquirePending(t *testing.T) {
	blocking := make(chan struct{})
	checking := make(chan struct{})

	var first atomic.Bool
	builder := &instanceBuilder{
		ready:               true,
		capacityPerInstance: 1,
		maxUseCount:         1,
		previouslyUsed:      0,
		heartbeatFn: func(ctx context.Context, info provider.ConnectInfo) error {
			if !first.Load() {
				first.Store(true)
				close(checking)
				<-blocking
				return assert.AnError
			}
			return nil
		},
	}
	instance := builder.build()

	done := make(chan struct{})
	go func() {
		defer close(done)

		instance.Acquire(t.Context(), "one")
	}()

	<-checking

	// should fail, as the first acquire is "pending"
	slot, success := instance.Acquire(t.Context(), "two")
	assert.Equal(t, 0, slot)
	assert.False(t, success)

	close(blocking)
	<-done

	// should now pass because the first acquire is no longer pending and failed
	slot, success = instance.Acquire(t.Context(), "two")
	assert.Equal(t, 0, slot)
	assert.True(t, success)
}

func TestRelinquish(t *testing.T) {
	tests := []struct {
		name           string
		instance       *instanceBuilder
		relinquishSlot int
		lastUsedAt     time.Time

		expectDelete           bool
		expectAcquiredCount    int
		checkLastUsedAtUpdated bool
	}{{
		name: "success",
		instance: &instanceBuilder{
			ready:             true,
			maxUseCount:       10,
			currentlyAcquired: 1,
		},
		relinquishSlot:      0,
		expectAcquiredCount: 0,
	}, {
		name: "remove at maximum use count",
		instance: &instanceBuilder{
			ready:             true,
			maxUseCount:       10,
			previouslyUsed:    10,
			currentlyAcquired: 1,
		},
		relinquishSlot:      0,
		expectDelete:        true,
		expectAcquiredCount: 0,
	}, {
		name: "do not remove at maximum use count when still acquired",
		instance: &instanceBuilder{
			ready:             true,
			maxUseCount:       10,
			previouslyUsed:    10,
			currentlyAcquired: 2,
		},
		relinquishSlot:      0,
		expectDelete:        false,
		expectAcquiredCount: 1,
	}, {
		name: "do not remove when slots still in use",
		instance: &instanceBuilder{
			ready:             true,
			maxUseCount:       10,
			previouslyUsed:    1,
			currentlyAcquired: 2,
		},
		relinquishSlot:      0,
		expectDelete:        false,
		expectAcquiredCount: 1,
	}, {
		name: "do not remove after last slot is relinquished",
		instance: &instanceBuilder{
			ready:             true,
			maxUseCount:       10,
			previouslyUsed:    1,
			currentlyAcquired: 1,
		},
		relinquishSlot:      0,
		expectDelete:        false,
		expectAcquiredCount: 0,
	}, {
		name: "relinquish slot in the middle",
		instance: &instanceBuilder{
			ready:       true,
			maxUseCount: 10,
			slots: map[int]SlotAssignment{
				0: {Key: "abc"},
				1: {Key: "def"},
				2: {Key: "geh"},
			},
		},
		relinquishSlot:      1,
		expectDelete:        false,
		expectAcquiredCount: 2,
	}, {
		name: "updates last used at",
		instance: &instanceBuilder{
			ready:             true,
			maxUseCount:       10,
			currentlyAcquired: 1,
		},
		relinquishSlot:      0,
		expectAcquiredCount: 0,
		lastUsedAt:          time.Now().Add(-time.Minute),
	}, {
		name: "do not remove at maximum use count when suspended slots exist",
		instance: &instanceBuilder{
			ready:             true,
			maxUseCount:       10,
			previouslyUsed:    10,
			currentlyAcquired: 1,
			slots:             map[int]SlotAssignment{0: {Key: "0"}, 5: {Key: "suspended-key", Suspended: true}},
		},
		relinquishSlot:      0,
		expectDelete:        false,
		expectAcquiredCount: 0,
	}}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fleetingInstance := &mockFleetingInstance{
				expectDelete: tc.expectDelete,
			}
			instance := tc.instance.build()
			instance.instance = fleetingInstance
			instance.Relinquish(tc.relinquishSlot)
			cap := instance.Capacity()
			assert.Equal(t, tc.expectAcquiredCount, cap.Acquired)
			assert.True(t, instance.state.LastUsedAt.After(tc.lastUsedAt),
				"want lastUsedAt after %v. got %v", tc.lastUsedAt, instance.state.LastUsedAt)
			fleetingInstance.verify(t)
		})
	}
}

func TestPrepare(t *testing.T) {
	tests := []struct {
		name      string
		instance  *instanceBuilder
		upFuncErr error

		expectUpFuncCall    bool
		expectReadyFuncCall bool
		expectDelete        bool
		expectReady         bool
		expectWarning       bool
	}{{
		name:                "success",
		instance:            &instanceBuilder{},
		expectUpFuncCall:    true,
		expectReadyFuncCall: true,
		expectReady:         true,
	}, {
		name:                "removing on prepare",
		instance:            &instanceBuilder{removing: true},
		expectUpFuncCall:    false,
		expectReadyFuncCall: false,
		expectDelete:        true,
	}, {
		name:                "noop preparing",
		instance:            &instanceBuilder{preparing: true},
		expectUpFuncCall:    false,
		expectReadyFuncCall: false,
	}, {
		name:                "noop ready",
		instance:            &instanceBuilder{ready: true},
		expectUpFuncCall:    false,
		expectReady:         true,
		expectReadyFuncCall: false,
	}, {
		name:                "delete on up func error",
		instance:            &instanceBuilder{},
		upFuncErr:           fmt.Errorf("no can do"),
		expectUpFuncCall:    true,
		expectReady:         false,
		expectDelete:        true,
		expectReadyFuncCall: false,
	}}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fleetingInstance := &mockFleetingInstance{
				expectDelete: tc.expectDelete,
			}
			instance := tc.instance.build()
			instance.instance = fleetingInstance
			logger := &mockLogger{
				expectWarning: tc.expectWarning,
			}
			interceptLogger := hclog.NewInterceptLogger(nil)
			interceptLogger.RegisterSink(logger)
			instance.logger = interceptLogger
			upFunc := &mockUpFunc{
				expectCall: tc.expectUpFuncCall,
				err:        tc.upFuncErr,
			}
			readyFunc := &mockReadyFunc{
				expectedCall: tc.expectReadyFuncCall,
			}

			instance.Prepare(context.TODO(), fleeting.CauseRequested, upFunc.fn(), readyFunc.fn())
			if !tc.instance.preparing { // if the instance was already preparing, Prepare won't change that
				waitInstanceNotPreparing(instance)
			}

			assert.Equal(t, tc.expectReady, instance.ready)
			fleetingInstance.verify(t)
			logger.verify(t)
			upFunc.verify(t)
			readyFunc.verify(t)
		})
	}
}

func TestConnectInfo(t *testing.T) {
	now := time.Now()
	offsetTime := func(add time.Duration) *time.Time {
		offset := now.Add(add)
		return &offset
	}

	tests := []struct {
		name                     string
		originalExpires          *time.Time
		expectedRefreshedExpires *time.Time
		returnsError             bool
	}{
		{
			name:                     "never expires",
			originalExpires:          nil,
			expectedRefreshedExpires: nil,
		},
		{
			name:                     "cached",
			originalExpires:          offsetTime(time.Hour),
			expectedRefreshedExpires: offsetTime(time.Hour),
		},
		{
			name:                     "almost expired, but has more than 10 seconds remaining",
			originalExpires:          offsetTime(20 * time.Second),
			expectedRefreshedExpires: offsetTime(20 * time.Second),
		},
		{
			name:                     "refresh after expiration",
			originalExpires:          offsetTime(-time.Hour),
			expectedRefreshedExpires: offsetTime(time.Hour),
		},
		{
			name:                     "almost expired, less than 10 seconds refreshes",
			originalExpires:          offsetTime(5 * time.Second),
			expectedRefreshedExpires: offsetTime(time.Hour),
		},
		{
			name:                     "failed refresh after expiration",
			originalExpires:          offsetTime(-time.Hour),
			expectedRefreshedExpires: offsetTime(time.Hour),
			returnsError:             true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fleetingInstance := &mockFleetingInstance{connectInfoExpires: tc.expectedRefreshedExpires}
			if tc.returnsError {
				fleetingInstance.connectInfoError = assert.AnError
			}

			instance := &Instance{
				state: State{
					Info: provider.ConnectInfo{Expires: tc.originalExpires},
				},
				instance: fleetingInstance,
			}

			info, err := instance.ConnectInfo(t.Context())
			if tc.returnsError {
				assert.Error(t, assert.AnError, err)
				assert.Equal(t, tc.originalExpires, info.Expires)
			} else {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedRefreshedExpires, info.Expires)
			}
		})
	}
}

func TestSetNeedsCloudResumeInvalidatesConnectInfo(t *testing.T) {
	oldAddr := "10.0.0.1:22"
	newAddr := "10.0.0.2:22"

	mock := &mockFleetingInstance{connectInfoAddr: newAddr}

	inst := (&instanceBuilder{ready: true}).build()
	inst.instance = mock
	expires := time.Now().Add(time.Hour)
	inst.state.Info = provider.ConnectInfo{
		ID:           "instance-1",
		ExternalAddr: oldAddr,
		Expires:      &expires,
	}

	// Before suspension, ConnectInfo returns the cached address as expected.
	info, err := inst.ConnectInfo(t.Context())
	require.NoError(t, err)
	require.Equal(t, oldAddr, info.ExternalAddr, "precondition: cached address is returned before suspension")

	// Mark the instance as needing a cloud resume (triggered by the suspend
	// path or by rediscovery of a suspended instance on restart).
	inst.SetNeedsCloudResume()

	// The next ConnectInfo call must fetch fresh data.
	info, err = inst.ConnectInfo(t.Context())
	require.NoError(t, err)
	assert.Equal(t, newAddr, info.ExternalAddr, "ConnectInfo must return fresh address after SetNeedsCloudResume")
}

func TestRemoveIfExpired(t *testing.T) {
	tests := []struct {
		name                   string
		instance               *instanceBuilder
		minIdleTime            time.Duration
		durationSinceProvision time.Duration

		expectExpired bool
		expectDelete  bool
	}{{
		name:                   "success",
		instance:               &instanceBuilder{},
		minIdleTime:            time.Minute,
		durationSinceProvision: 5 * time.Minute,
		expectExpired:          true,
		expectDelete:           true,
	}, {
		name:                   "no expire before idle time",
		instance:               &instanceBuilder{},
		minIdleTime:            time.Minute,
		durationSinceProvision: 30 * time.Second,
		expectExpired:          false,
		expectDelete:           false,
	}, {
		name: "no expire when acquired",
		instance: &instanceBuilder{
			currentlyAcquired: 1,
		},
		minIdleTime:            time.Minute,
		durationSinceProvision: 5 * time.Minute,
		expectExpired:          false,
		expectDelete:           false,
	}, {
		name: "expire at max use count",
		instance: &instanceBuilder{
			maxUseCount:    10,
			previouslyUsed: 10,
		},
		minIdleTime:   time.Minute,
		expectExpired: true,
		expectDelete:  true,
	}, {
		name: "do not expire at max use count when acquired",
		instance: &instanceBuilder{
			maxUseCount:       10,
			previouslyUsed:    10,
			currentlyAcquired: 1,
		},
		minIdleTime:   time.Minute,
		expectExpired: false,
		expectDelete:  false,
	}, {
		name: "expire when failure threshold is met",
		instance: &instanceBuilder{
			consecutiveFailureCount: 3,
		},
		minIdleTime:   time.Minute,
		expectExpired: true,
		expectDelete:  true,
	}, {
		name: "expect no expire when failure theshold is not met",
		instance: &instanceBuilder{
			consecutiveFailureCount: 2,
		},
		minIdleTime:   time.Minute,
		expectExpired: false,
		expectDelete:  false,
	}}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fleetingInstance := &mockFleetingInstance{
				expectDelete:           tc.expectDelete,
				durationSinceProvision: tc.durationSinceProvision,
			}
			instance := tc.instance.build()
			instance.instance = fleetingInstance
			expired := instance.RemoveIfExpired(tc.minIdleTime)
			assert.Equal(t, tc.expectExpired, expired)
			fleetingInstance.verify(t)
		})
	}
}

func testAcquireExpireRace(t *testing.T) {
	instance := (&instanceBuilder{ready: true, capacityPerInstance: 1}).build()
	instance.instance = &mockFleetingInstance{}

	done := make(chan struct{})
	go func() {
		done <- struct{}{}
		for {
			select {
			case <-done:
				return
			default:
				slot, ok := instance.Acquire(t.Context(), "test")
				if ok {
					instance.Relinquish(slot)
				}
			}
		}
	}()

	<-done // ensure go routine has started
	defer close(done)

	for i := 0; i < 1000; i++ {
		if instance.RemoveIfExpired(0) {
			instance.mu.Lock()
			require.Len(t, instance.state.Slots, 0)
			instance.mu.Unlock()
		}
	}
}

func TestAcquireExpireRace(t *testing.T) {
	for i := 0; i < 1000; i++ {
		testAcquireExpireRace(t)
	}
}

func waitInstanceNotPreparing(inst *Instance) {
	preparing := true
	for preparing {
		inst.mu.Lock()
		preparing = inst.preparing
		inst.mu.Unlock()
		time.Sleep(time.Millisecond)
	}
}

type instanceBuilder struct {
	previouslyUsed          int
	maxUseCount             int
	failureThreshold        int
	consecutiveFailureCount int
	currentlyAcquired       int
	capacityPerInstance     int
	preparing               bool
	ready                   bool
	removing                bool
	lastUsedAt              time.Time
	deletedAt               time.Time

	slots map[int]SlotAssignment

	flight      singleflight.Group[string, any]
	heartbeatFn func(context.Context, provider.ConnectInfo) error
}

func (ib *instanceBuilder) build() *Instance {
	instance := &Instance{
		instance: &mockFleetingInstance{deletedAt: ib.deletedAt},
		// used and acquired are incremented together in a call to Acquire(), so we mimic
		// that here when setting the values.
		state: State{
			UsedCount:               ib.previouslyUsed + ib.currentlyAcquired,
			MaxUseCount:             ib.maxUseCount,
			CapacityPerInstance:     ib.capacityPerInstance,
			FailureThreshold:        3,
			ConsecutiveFailureCount: ib.consecutiveFailureCount,
			Slots:                   make(map[int]SlotAssignment),
			Removing:                ib.removing,
			LastUsedAt:              ib.lastUsedAt,
			Info:                    provider.ConnectInfo{},
		},
		preparing:   ib.preparing,
		ready:       ib.ready,
		logger:      hclog.Default(),
		flight:      &ib.flight,
		heartbeatFn: ib.heartbeatFn,
		groupCtx:    NewCancellableGroupContext(),
	}
	if ib.slots == nil {
		for i := 0; i < ib.currentlyAcquired; i++ {
			instance.state.Slots[i] = SlotAssignment{Key: strconv.Itoa(i)}
		}
	} else {
		for slot, sa := range ib.slots {
			instance.state.Slots[slot] = sa
		}
	}
	instance.readyChangeCh = make(chan struct{})
	return instance
}

func TestSuspendSlot(t *testing.T) {
	tests := []struct {
		name          string
		instance      *instanceBuilder
		suspendSlot   int
		suspendKey    string
		expectedSlots map[int]SlotAssignment
	}{
		{
			name: "suspends a single acquired slot",
			instance: &instanceBuilder{
				ready:               true,
				capacityPerInstance: 2,
				slots:               map[int]SlotAssignment{0: {Key: "key-a"}},
			},
			suspendSlot:   0,
			suspendKey:    "key-a",
			expectedSlots: map[int]SlotAssignment{0: {Key: "key-a", Suspended: true}},
		},
		{
			name: "suspends one slot without affecting the other",
			instance: &instanceBuilder{
				ready:               true,
				capacityPerInstance: 4,
				slots: map[int]SlotAssignment{
					0: {Key: "key-a"},
					1: {Key: "key-b"},
				},
			},
			suspendSlot:   0,
			suspendKey:    "key-a",
			expectedSlots: map[int]SlotAssignment{0: {Key: "key-a", Suspended: true}, 1: {Key: "key-b"}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			inst := tc.instance.build()
			require.NoError(t, inst.SuspendSlot(tc.suspendSlot, tc.suspendKey))
			assert.Equal(t, tc.expectedSlots, inst.state.Slots)
		})
	}
}

func TestSuspendSlotErrors(t *testing.T) {
	tests := []struct {
		name          string
		instance      *instanceBuilder
		suspendSlot   int
		suspendKey    string
		expectedErr   string
		expectedSlots map[int]SlotAssignment
	}{
		{
			name: "slot not acquired",
			instance: &instanceBuilder{
				ready:               true,
				capacityPerInstance: 2,
			},
			suspendSlot:   1,
			suspendKey:    "key-b",
			expectedErr:   "slot 1 not acquired",
			expectedSlots: map[int]SlotAssignment{},
		},
		{
			name: "key mismatch",
			instance: &instanceBuilder{
				ready:               true,
				capacityPerInstance: 2,
				slots:               map[int]SlotAssignment{0: {Key: "key-a"}},
			},
			suspendSlot:   0,
			suspendKey:    "key-b",
			expectedErr:   `slot 0 acquired with key "key-a", but suspend requested with key "key-b"`,
			expectedSlots: map[int]SlotAssignment{0: {Key: "key-a"}},
		},
		{
			name: "already suspended",
			instance: &instanceBuilder{
				ready:               true,
				capacityPerInstance: 2,
				slots:               map[int]SlotAssignment{0: {Key: "key-a", Suspended: true}},
			},
			suspendSlot:   0,
			suspendKey:    "key-a",
			expectedErr:   "slot 0 already suspended",
			expectedSlots: map[int]SlotAssignment{0: {Key: "key-a", Suspended: true}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			inst := tc.instance.build()
			err := inst.SuspendSlot(tc.suspendSlot, tc.suspendKey)
			require.EqualError(t, err, tc.expectedErr)
			assert.Equal(t, tc.expectedSlots, inst.state.Slots)
		})
	}
}

func TestResumeSlot(t *testing.T) {
	tests := []struct {
		name          string
		instance      *instanceBuilder
		resumeSlot    int
		resumeKey     string
		expectedSlots map[int]SlotAssignment
	}{
		{
			name: "resumes a single suspended slot",
			instance: &instanceBuilder{
				ready:               true,
				capacityPerInstance: 2,
				slots:               map[int]SlotAssignment{0: {Key: "key-a", Suspended: true}},
			},
			resumeSlot:    0,
			resumeKey:     "key-a",
			expectedSlots: map[int]SlotAssignment{0: {Key: "key-a"}},
		},
		{
			name: "resumes one slot without affecting the other",
			instance: &instanceBuilder{
				ready:               true,
				capacityPerInstance: 4,
				slots: map[int]SlotAssignment{
					0: {Key: "key-a", Suspended: true},
					1: {Key: "key-b", Suspended: true},
				},
			},
			resumeSlot:    0,
			resumeKey:     "key-a",
			expectedSlots: map[int]SlotAssignment{0: {Key: "key-a"}, 1: {Key: "key-b", Suspended: true}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			inst := tc.instance.build()
			require.NoError(t, inst.ResumeSlot(tc.resumeSlot, tc.resumeKey))
			assert.Equal(t, tc.expectedSlots, inst.state.Slots)
		})
	}
}

func TestResumeSlotErrors(t *testing.T) {
	tests := []struct {
		name          string
		instance      *instanceBuilder
		resumeSlot    int
		resumeKey     string
		expectedErr   string
		expectedSlots map[int]SlotAssignment
	}{
		{
			name: "slot not found",
			instance: &instanceBuilder{
				ready:               true,
				capacityPerInstance: 2,
			},
			resumeSlot:    1,
			resumeKey:     "key-b",
			expectedErr:   "slot 1 not found",
			expectedSlots: map[int]SlotAssignment{},
		},
		{
			name: "slot not suspended",
			instance: &instanceBuilder{
				ready:               true,
				capacityPerInstance: 2,
				slots:               map[int]SlotAssignment{0: {Key: "key-a"}},
			},
			resumeSlot:    0,
			resumeKey:     "key-a",
			expectedErr:   "slot 0 not suspended",
			expectedSlots: map[int]SlotAssignment{0: {Key: "key-a"}},
		},
		{
			name: "key mismatch",
			instance: &instanceBuilder{
				ready:               true,
				capacityPerInstance: 2,
				slots:               map[int]SlotAssignment{0: {Key: "key-a", Suspended: true}},
			},
			resumeSlot:    0,
			resumeKey:     "key-b",
			expectedErr:   `slot 0 suspended with key "key-a", but resume requested with key "key-b"`,
			expectedSlots: map[int]SlotAssignment{0: {Key: "key-a", Suspended: true}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			inst := tc.instance.build()
			err := inst.ResumeSlot(tc.resumeSlot, tc.resumeKey)
			require.EqualError(t, err, tc.expectedErr)
			assert.Equal(t, tc.expectedSlots, inst.state.Slots)
		})
	}
}

func TestStateUnmarshalJSON(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected State
	}{
		{
			name: "migrates legacy AcquiredSlots into Slots",
			input: `{
				"ID": "instance-1",
				"CapacityPerInstance": 2,
				"MaxUseCount": 10,
				"FailureThreshold": 3,
				"AcquiredSlots": {"0": "key-a", "1": "key-b"},
				"UsedCount": 5
			}`,
			expected: State{
				ID:                  "instance-1",
				CapacityPerInstance: 2,
				MaxUseCount:         10,
				FailureThreshold:    3,
				UsedCount:           5,
				Slots: map[int]SlotAssignment{
					0: {Key: "key-a"},
					1: {Key: "key-b"},
				},
			},
		},
		{
			name: "reads Slots with acquired and suspended entries",
			input: `{
				"ID": "instance-2",
				"CapacityPerInstance": 2,
				"Slots": {"0": {"Key": "key-a", "Suspended": false}, "1": {"Key": "key-b", "Suspended": true}},
				"UsedCount": 3
			}`,
			expected: State{
				ID:                  "instance-2",
				CapacityPerInstance: 2,
				UsedCount:           3,
				Slots: map[int]SlotAssignment{
					0: {Key: "key-a"},
					1: {Key: "key-b", Suspended: true},
				},
			},
		},
		{
			name:  "leaves Slots empty when input has neither field",
			input: `{"ID": "instance-3", "CapacityPerInstance": 1}`,
			expected: State{
				ID:                  "instance-3",
				CapacityPerInstance: 1,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var s State
			require.NoError(t, json.Unmarshal([]byte(tc.input), &s))
			assert.Equal(t, tc.expected, s)
		})
	}
}

type mockLogger struct {
	expectWarning bool
	gotWarning    bool
	warning       string
}

var _ hclog.SinkAdapter = &mockLogger{}

func (m *mockLogger) Accept(_ string, level hclog.Level, msg string, _ ...interface{}) {
	if level == hclog.Warn {
		m.gotWarning = true
		m.warning = msg
	}
}

func (m *mockLogger) verify(t *testing.T) {
	if m.expectWarning && !m.gotWarning {
		t.Errorf("wanted warning. got none")
	}
	if !m.expectWarning && m.gotWarning {
		t.Errorf("wanted no warning. got %v", m.warning)
	}
}

type mockUpFunc struct {
	expectCall bool
	called     bool
	err        error
}

func (m *mockUpFunc) fn() UpFunc {
	return func(_ string, _ provider.ConnectInfo, _ fleeting.Cause) error {
		m.called = true
		return m.err
	}
}

func (m *mockUpFunc) verify(t *testing.T) {
	if m.expectCall && !m.called {
		t.Errorf("wanted up func call. got none")
	}
	if !m.expectCall && m.called {
		t.Errorf("wanted no up func call. got one")
	}
}

type mockReadyFunc struct {
	expectedCall bool
	called       bool
}

func (m *mockReadyFunc) fn() readyFunc {
	return func(_ time.Duration, err error) {
		if err != nil {
			return
		}
		m.called = true
	}
}

func (m *mockReadyFunc) verify(t *testing.T) {
	if m.expectedCall && !m.called {
		t.Errorf("wanted ready func call, got none")
	}

	if !m.expectedCall && m.called {
		t.Errorf("wanted no ready func call, got one")
	}
}

// TODO generate fleeting instance mock to replace this hand-made one.
type mockFleetingInstance struct {
	expectDelete           bool
	deleteCalled           bool
	durationSinceProvision time.Duration
	connectInfoExpires     *time.Time
	connectInfoError       error
	connectInfoAddr        string
	deletedAt              time.Time
}

func (m *mockFleetingInstance) Delete() {
	m.deleteCalled = true
}

func (m *mockFleetingInstance) ProvisionedAt() time.Time {
	return time.Now().Add(-1 * m.durationSinceProvision)
}

func (m *mockFleetingInstance) verify(t *testing.T) {
	t.Helper()

	if m.expectDelete && !m.deleteCalled {
		t.Errorf("wanted delete call. got none")
	}
	if !m.expectDelete && m.deleteCalled {
		t.Errorf("wanted no delete call. got one")
	}
}

// unimplemented
func (m *mockFleetingInstance) ID() string                                        { return "" }
func (m *mockFleetingInstance) State() provider.State                             { return provider.StateRunning }
func (m *mockFleetingInstance) Cause() fleeting.Cause                             { return fleeting.CauseRequested }
func (m *mockFleetingInstance) ReadyWait(context.Context) bool                    { return true }
func (m *mockFleetingInstance) WaitForState(context.Context, provider.State) bool { return true }
func (m *mockFleetingInstance) ConnectInfo(context.Context) (provider.ConnectInfo, error) {
	return provider.ConnectInfo{
		ID:           "instance-1",
		Expires:      m.connectInfoExpires,
		ExternalAddr: m.connectInfoAddr,
	}, m.connectInfoError
}
func (m *mockFleetingInstance) RequestedAt() time.Time { return time.Now() }
func (m *mockFleetingInstance) UpdatedAt() time.Time   { return time.Now() }
func (m *mockFleetingInstance) DeletedAt() time.Time   { return m.deletedAt }
func (m *mockFleetingInstance) Heartbeat(ctx context.Context) error {
	return nil
}
func (m *mockFleetingInstance) Suspend() {}
