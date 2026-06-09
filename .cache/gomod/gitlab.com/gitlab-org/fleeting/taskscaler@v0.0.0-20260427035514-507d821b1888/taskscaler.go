package taskscaler

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sync"
	"time"

	"gitlab.com/gitlab-org/fleeting/fleeting"
	flmetrics "gitlab.com/gitlab-org/fleeting/fleeting/metrics"
	"gitlab.com/gitlab-org/fleeting/fleeting/provider"
	"resenje.org/singleflight"

	"gitlab.com/gitlab-org/fleeting/taskscaler/internal"
	"gitlab.com/gitlab-org/fleeting/taskscaler/internal/capacity"
	"gitlab.com/gitlab-org/fleeting/taskscaler/internal/ratelimit"
	"gitlab.com/gitlab-org/fleeting/taskscaler/metrics"
	"gitlab.com/gitlab-org/fleeting/taskscaler/storage"
)

//go:generate mockery --name Taskscaler --with-expecter=true
type Taskscaler interface {
	Shutdown(ctx context.Context)
	Schedule() Schedule
	Reserve(key string) error
	Unreserve(key string)
	Acquire(ctx context.Context, key string) (Acquisition, error)
	Get(key string) Acquisition
	Release(key string)
	Capacity() (available int, potential int)
	ConfigureSchedule(schedules ...Schedule) error
	MetricsCollector() metrics.Collector
	FleetingMetricsCollector() flmetrics.Collector
	HasCapability(cap provider.Capability) bool
	Suspend(key string) error
	Resume(ctx context.Context, key string) (Acquisition, error)
}

type taskscaler struct {
	opts        options
	group       provider.InstanceGroup
	provisioner *fleeting.Provisioner
	instances   internal.List

	ctx    context.Context
	cancel context.CancelFunc

	mu           sync.Mutex
	acquisitions map[string]*acquisition
	reservations map[string]struct{}
	pending      int
	lastRequired int
	schedules    schedules
	active       Schedule
	savedState   storage.State

	resumeWg sync.WaitGroup // tracks in-flight resume goroutines

	ratelimit *ratelimit.Limiter

	flight singleflight.Group[string, any]

	mc metrics.Collector
}

var _ Taskscaler = &taskscaler{}

var (
	ErrNoReservations      = errors.New("taskscaler hasn't been configured to take reservations")
	ErrReservationNotFound = errors.New("reservation not found")
	ErrNoCapacity          = errors.New("no capacity")

	ErrAcquisitionWasRelinquished = errors.New("acquisition was relinquished")

	ErrAcquisitionWasSuspended = errors.New("acquisition was suspended")
)

var _ Acquisition = &acquisition{}

//go:generate mockery --name Acquisition --with-expecter=true
type Acquisition interface {
	InstanceID() string
	InstanceConnectInfo(ctx context.Context) (provider.ConnectInfo, error)
	Slot() int
	HealthSuccess()
	HealthFailure()
	WithContext(ctx context.Context) (context.Context, context.CancelFunc)
}

type acquisition struct {
	instanceID              string
	slot                    int
	info                    func(context.Context) (provider.ConnectInfo, error)
	relinquishCallback      func()
	healthSuccessCallback   func()
	healthFailureCallback   func()
	instanceContextCallback func(context.Context) (context.Context, context.CancelFunc)

	groupCtx *internal.CancellableGroupContext
}

func newAcquisition(instance *internal.Instance, slot int) *acquisition {
	return &acquisition{
		instanceID: instance.ID(),
		slot:       slot,
		info:       instance.ConnectInfo,
		relinquishCallback: func() {
			instance.Relinquish(slot)
		},
		healthSuccessCallback:   instance.HealthSuccess,
		healthFailureCallback:   instance.HealthFailure,
		instanceContextCallback: instance.WithContext,
		groupCtx:                internal.NewCancellableGroupContext(),
	}
}

func (a *acquisition) InstanceID() string {
	return a.instanceID
}

func (a *acquisition) InstanceConnectInfo(ctx context.Context) (provider.ConnectInfo, error) {
	ctx, cancel := a.WithContext(ctx)
	defer cancel()

	info, err := a.info(ctx)
	if cause := context.Cause(ctx); cause != nil {
		return info, cause
	}

	return info, err
}

func (a *acquisition) Slot() int {
	return a.slot
}

func (a *acquisition) relinquish() {
	a.groupCtx.Cancel(ErrAcquisitionWasRelinquished)

	a.relinquishCallback()
}

func (a *acquisition) cancelForSuspend() {
	a.groupCtx.Cancel(ErrAcquisitionWasSuspended)
}

// withRefreshedGroupCtx returns a clone of the acquisition with a new
// groupCtx. Keeping groupCtx write-once (via clone-and-swap) lets
// WithContext read it without a lock.
func (a *acquisition) withRefreshedGroupCtx() *acquisition {
	fresh := *a
	fresh.groupCtx = internal.NewCancellableGroupContext()
	return &fresh
}

func (a *acquisition) HealthSuccess() {
	a.healthSuccessCallback()
}

func (a *acquisition) HealthFailure() {
	a.healthFailureCallback()
}

func (a *acquisition) WithContext(parent context.Context) (context.Context, context.CancelFunc) {
	instanceCtx, instanceCtxCancel := a.instanceContextCallback(parent)
	ctx, cancel := a.groupCtx.WithContext(instanceCtx)

	return ctx, func() {
		cancel()
		instanceCtxCancel()
	}
}

// New returns and initializes a new Taskscaler. The context passed here is
// used only for initialization.
// It is recommended to pass a timeout context, as this call will block until
// the reconcilation process between fleeting and the instance group has
// complete.
// Shutdown() can be called to stop both the taskscaler and fleeting.
func New(ctx context.Context, group provider.InstanceGroup, options ...Option) (Taskscaler, error) {
	opts, err := newOptions(options)
	if err != nil {
		return nil, fmt.Errorf("client option: %w", err)
	}

	lifecycleCtx, lifecycleCancel := context.WithCancel(context.Background())

	ts := &taskscaler{
		opts:         opts,
		group:        group,
		ctx:          lifecycleCtx,
		cancel:       lifecycleCancel,
		acquisitions: make(map[string]*acquisition),
		reservations: make(map[string]struct{}),
		active:       defaultSchedule,
		mc:           metrics.Init(opts.metricsCollector, opts.maxUseCount, opts.capacityPerInstance),
		ratelimit:    ratelimit.New(opts.scaleThrottleLimit, opts.scaleThrottleBurst),
	}

	if opts.storage != nil {
		state, err := opts.storage.Load()
		if err != nil {
			return nil, fmt.Errorf("loading state: %w", err)
		}

		for _, inst := range state.Instances {
			opts.logger.Info("loaded state", "instance", inst.ID)
		}

		ts.savedState = state
	}

	limit, burst := ts.ratelimit.LimitBurst()
	opts.logger.Info("instance rate limiting", "limit", limit, "burst", burst)

	if err := ts.start(ctx); err != nil {
		return nil, err
	}
	return ts, nil
}

func (ts *taskscaler) start(initCtx context.Context) error {
	opts := []fleeting.Option{
		fleeting.WithMaxSize(ts.opts.maxInstances),
		fleeting.WithInstanceGroupSettings(ts.opts.settings),
		fleeting.WithSubscriber(func(instances []fleeting.Instance) {
			ts.updates(ts.ctx, instances)
		}),
		fleeting.WithMetricsCollector(ts.opts.fleetingMetricsCollector),
		fleeting.WithUpdateInterval(ts.opts.updateInterval),
		fleeting.WithUpdateIntervalWhenExpecting(ts.opts.updateIntervalWhenExpecting),
		fleeting.WithDeletionRetryInterval(ts.opts.deletionRetryInterval),
		fleeting.WithSuspendRetryInterval(ts.opts.suspendRetryInterval),
		fleeting.WithShutdownDeletionRetries(ts.opts.shutdownDeletionRetries),
		fleeting.WithShutdownDeletionInterval(ts.opts.shutdownDeletionInterval),
	}

	provisioner, err := fleeting.Init(initCtx, ts.opts.logger, ts.group, opts...)
	if err != nil {
		return fmt.Errorf("initializing provisioner: %w", err)
	}

	// after initialization, saved state should have been restored for any
	// running instances, warn on state that wasn't reattached.
	ts.mu.Lock()
	for _, state := range ts.savedState.Instances {
		ts.opts.logger.Warn("failed to restore saved state", "instance", state.ID, "slots", state.Slots, "used", state.UsedCount, "max-use-count", state.MaxUseCount)
		ts.opts.storage.DeleteInstanceState(state.ID)
	}
	ts.savedState.Instances = nil
	ts.mu.Unlock()

	ts.provisioner = provisioner
	go ts.tick(ts.ctx)

	return nil
}

func (ts *taskscaler) tick(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}

		time.Sleep(time.Second)
		ts.scale(ts.desired())
	}
}

// Shutdown performs an ordered teardown:
//
//  1. cancel() cancels the context, stopping the main reconciliation
//     loop and unblocking any in-flight Resume waiting in ResumeAndWait or
//     WaitUntilReady. Later Resume calls are refused via the ts.ctx check
//     before resumeWg.Add.
//  2. waitForInFlightResumes blocks until those goroutines have returned.
//     This is required before step 3: a resuming goroutine's last action
//     is to flip a slot from Suspended to Acquired, which would race with
//     the acquired-slot counting in waitForInstanceReleases.
//  3. waitForInstanceReleases waits for all acquired (non-suspended) slots
//     to drain.
//  4. removeAllInstances cleans up, preserving any suspended instances
//     so they survive across process restarts.
func (ts *taskscaler) Shutdown(ctx context.Context) {
	ts.opts.logger.Info("received shutdown signal; stopping taskscaler's loop and triggering provisioner shutdown")

	ts.opts.logger.Info("stopping main loop")
	ts.cancel()

	ts.waitForInFlightResumes(ctx)
	ts.waitForInstanceReleases(ctx)
	ts.removeAllInstances()

	ts.opts.logger.Info("shutting down provisioner")
	ts.provisioner.Shutdown(ctx)

	ts.opts.logger.Info("taskscaler's shutdown completed")
}

func (ts *taskscaler) waitForInFlightResumes(ctx context.Context) {
	ts.opts.logger.Info("waiting for in-flight resumes to complete")

	done := make(chan struct{})
	go func() {
		ts.resumeWg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		ts.opts.logger.Warn("shutdown timed out waiting for in-flight resumes")
	}
}

func (ts *taskscaler) waitForInstanceReleases(ctx context.Context) {
	ts.opts.logger.Info("waiting for acquired instances to be released")

	for {
		select {
		case <-ctx.Done():
			return
		default:
			ts.mu.Lock()
			remaining := 0
			for _, acq := range ts.acquisitions {
				inst := ts.instances.Get(acq.instanceID)
				if inst != nil && !inst.IsSlotSuspended(acq.slot) {
					remaining++
				}
			}
			ts.mu.Unlock()

			if remaining < 1 {
				return
			}

			time.Sleep(100 * time.Millisecond)
		}
	}
}

func (ts *taskscaler) removeAllInstances() {
	if !ts.opts.deleteInstancesOnShutdown {
		return
	}

	ts.opts.logger.Info("removing all instances")

	for _, instance := range ts.instances.List() {
		// skip instances that have suspended slots - they should be preserved
		cap := instance.Capacity()
		if cap.Suspended > 0 {
			ts.opts.logger.Info("instance skipped during shutdown (has suspended slots)", "instance", instance.ID())
			continue
		}

		if instance.RemoveIfExpired(time.Duration(0)) {
			ts.opts.logger.Info("instance removed", "instance", instance.ID())
		} else {
			ts.opts.logger.Warn("instance couldn't be removed", "instance", instance.ID())
		}
	}
}

func (ts *taskscaler) Schedule() Schedule {
	ts.mu.Lock()
	defer ts.mu.Unlock()

	return ts.active
}

// Acquire blocks until capacity is found and then returns an Acquisition.
//
// Blocking can be canceled by canceling the context. If a reservations are
// enabled, you must first have a reservation with the same key before calling
// Acquire(). With a reservation, Acquire() should return instantly.
//
// It is the callers responsibility to call Release() with the acquisition key
// in all circumstances when done, even if the underlying instance is removed.
//
// Acquisition.WithContext() can be used to return a context that is canceled
// should the instance be removed.
func (ts *taskscaler) Acquire(ctx context.Context, key string) (Acquisition, error) {
	var err error

	ts.mu.Lock()
	if ts.opts.reservations {
		if _, ok := ts.reservations[key]; !ok {
			err = ErrReservationNotFound
		}
	}
	if err == nil {
		ts.pending++
	}
	ts.mu.Unlock()

	if err != nil {
		return nil, err
	}

	defer func() {
		ts.mu.Lock()
		ts.pending--
		ts.mu.Unlock()
	}()

	for {
		if ctx.Err() != nil {
			ts.onMC(func(m metrics.Collector) {
				m.TaskOperationInc(metrics.TaskOperationAcquireTimeout)
			})

			return nil, ctx.Err()
		}

		acq := ts.acquire(ctx, key)
		if acq == nil {
			time.Sleep(ts.opts.acquireDelay)
			continue
		}

		ts.onMC(func(m metrics.Collector) {
			m.TaskOperationInc(metrics.TaskOperationAcquire)
		})

		return acq, nil
	}
}

func (ts *taskscaler) acquire(ctx context.Context, key string) Acquisition {
	for _, instance := range ts.instances.List() {
		slot, ok := instance.Acquire(ctx, key)
		if ok {
			ts.mu.Lock()
			defer ts.mu.Unlock()

			ts.acquisitions[key] = newAcquisition(instance, slot)
			delete(ts.reservations, key)
			return ts.acquisitions[key]
		}
	}
	return nil
}

// Get returns an Acquisition by its key.
func (ts *taskscaler) Get(key string) Acquisition {
	ts.mu.Lock()
	defer ts.mu.Unlock()

	return ts.acquisitions[key]
}

// Release releases an acquisition by its key.
// Suspended acquisitions are skipped - they are preserved for a future Resume.
// The runner calls Release unconditionally after every job; this guard prevents
// it from destroying suspended state.
func (ts *taskscaler) Release(key string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()

	acq, ok := ts.acquisitions[key]
	if !ok {
		return
	}

	inst := ts.instances.Get(acq.instanceID)
	if inst != nil && inst.IsSlotSuspended(acq.slot) {
		return
	}

	acq.relinquish()
	delete(ts.acquisitions, key)

	if inst != nil {
		ts.maybeSuspendInstance(inst)
	}

	ts.onMC(func(m metrics.Collector) {
		m.TaskOperationInc(metrics.TaskOperationRelease)
	})
}

// Reserve makes a reservation for capacity and provides some guarantees
// that a call to Acquire(), using the same key, will succeed.
//
// Reserve only works when Taskscaler has been configured 'WithReservations'.
//
// When Preemptive Mode is enabled on the active schedule, the guarantee
// that Acquire() will succeed is even greater, as reservations can only
// be made when there's a known immediate capacity to cover it.
//
// Unlike calls to Acquire(), Reserve() doesn't actively cause any scaling
// event to accommodate demand. However, reservations are taken into account
// when scaling down and capacity won't be removed if there's the potential
// it can be used for reserved capacity.
//
// Reserve only returns an error if there's no capacity left for a
// reservation (ErrNoCapacity). When Preemptive Mode is enabled on the active
// schedule, ErrNoCapacity is returned if there's no immediately available
// capacity.
func (ts *taskscaler) Reserve(key string) error {
	if !ts.opts.reservations {
		return ErrNoReservations
	}

	ts.mu.Lock()
	defer ts.mu.Unlock()

	_, ok := ts.reservations[key]
	if ok {
		return nil
	}

	slots, available, potential := ts.capacity()

	// cannot reserve if there's no immediately available or potential capacity
	if potential <= 0 && available <= 0 {
		ts.onMC(func(m metrics.Collector) {
			m.TaskOperationInc(metrics.TaskOperationReserveCapacityFailure)
		})

		return fmt.Errorf("%w: no immediately available or potential capacity (%v)", ErrNoCapacity, slots.String())
	}

	if ts.active.IdleCount > 0 && ts.active.PreemptiveMode && available <= 0 {
		ts.onMC(func(m metrics.Collector) {
			m.TaskOperationInc(metrics.TaskOperationReserveAvailableCapacityFailure)
		})

		return fmt.Errorf("%w: no immediately available capacity (%v)", ErrNoCapacity, slots.String())
	}

	ts.reservations[key] = struct{}{}

	ts.onMC(func(m metrics.Collector) {
		m.TaskOperationInc(metrics.TaskOperationReserve)
	})

	return nil
}

// Unreserve cancels a reservation that was previously made with Reserve()
func (ts *taskscaler) Unreserve(key string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()

	delete(ts.reservations, key)

	ts.onMC(func(m metrics.Collector) {
		m.TaskOperationInc(metrics.TaskOperationUnreserve)
	})
}

// Capacity returns available (immediate) capacity and potential (on-demand)
// capacity.
func (ts *taskscaler) Capacity() (available int, potential int) {
	ts.mu.Lock()
	defer ts.mu.Unlock()

	_, available, potential = ts.capacity()
	return available, potential
}

type Slots internal.Slots

func (s Slots) String() string {
	return fmt.Sprintf("idle:%d,acquired:%d,suspended:%d,unavailable:%d,unhealthy:%d,unready:%d", s.Idle, s.Acquired, s.Suspended, s.Unavailable, s.Unhealthy, s.Unready)
}

func (ts *taskscaler) capacity() (Slots, int, int) {
	capacity := ts.provisioner.Capacity()
	slots := Slots(ts.instances.Slots())
	reservations := len(ts.reservations)

	// reservations can prevent idle instances from scaling down: to tackle
	// this, we stop advertising capacity when reservations match/exceed the
	// idle slot capacity (minus capacity_per_instance to ensure a full
	// instance can be scaled down if required)
	if ts.opts.reservationThrottling {
		if slots.Idle > 0 && reservations >= max(1, slots.Idle-ts.opts.capacityPerInstance) {
			return slots, 0, 0
		}
	}

	available := slots.Idle - reservations

	if available < 0 {
		// some of the reservations will be chipped away by available capacity,
		// so we adjust how many are left and take them away from potential
		// capacity below
		reservations = -available

		// it's possible in some configurations that we allow reserving
		// more than is immediately available
		available = 0
	}

	// we treat acquired, unhealthy and reservations also as unavailable.
	// Suspended slots are excluded -- they are tracked separately and must
	// not reduce the potential capacity visible to the scaler.
	unavailable := slots.Unavailable + slots.Acquired + slots.Unhealthy + reservations

	// if there's no instance cap, we make the total potential capacity
	// effectively unlimited
	total := math.MaxInt
	if capacity.Max > 0 {
		// sometimes we get unexpected instances and those that are running
		// or resuming can already exceed our maximum capacity, but if we have
		// them, we might as well use them
		total = max(capacity.Max, capacity.Running+capacity.Resuming) * ts.opts.capacityPerInstance
	}

	// potential capacity is the total capacity we have minus unavailable capacity
	potential := total - unavailable

	if potential < 0 {
		inflight := (capacity.Running + capacity.Resuming + capacity.Deleting) * ts.opts.capacityPerInstance
		if inflight > total && inflight-unavailable < 0 {
			// known edge case: capacity falling below zero can occur if we scaled beyond the
			// max limit (out-of-band), had slots acquired, but now some instances with
			// those slots are now being deleted
			return slots, available, 0
		}

		ts.opts.logger.Error("capacity potential below zero", "total", total, "acquired", slots.Acquired, "unavailable", unavailable, "reservations", len(ts.reservations))

		return slots, available, 0
	}

	return slots, available, potential
}

func (ts *taskscaler) createInstanceOrRestore(instance fleeting.Instance) (*internal.Instance, []string, bool) {
	state := internal.State{
		ID:                  instance.ID(),
		CapacityPerInstance: ts.opts.capacityPerInstance,
		MaxUseCount:         ts.opts.maxUseCount,
		FailureThreshold:    ts.opts.failureThreshold,
	}

	ts.mu.Lock()
	defer ts.mu.Unlock()

	var restored bool

	// restore state
	ts.savedState.Instances = slices.DeleteFunc(ts.savedState.Instances, func(savedState internal.State) bool {
		if savedState.ID != instance.ID() {
			return false
		}

		state = savedState
		restored = true
		return true
	})

	inst := internal.New(instance, ts.opts.logger, state, ts.opts.storage, &ts.flight, ts.opts.heartbeatFunc)

	// restore acquisitions
	var activeKeys []string
	for slot, sa := range state.Slots {
		acq := newAcquisition(inst, slot)
		if sa.Suspended {
			acq.cancelForSuspend()
		} else {
			activeKeys = append(activeKeys, sa.Key)
		}
		ts.acquisitions[sa.Key] = acq
	}

	ts.instances.Add(inst)

	if !restored && ts.opts.storage != nil {
		// if we're not restoring state, we should save the new instant state
		if err := ts.opts.storage.CommitInstanceState(state); err != nil {
			ts.opts.logger.Error("could not commit instance state", "action", "created", "err", err)
		}
	}

	return inst, activeKeys, restored
}

func (ts *taskscaler) updates(ctx context.Context, instances []fleeting.Instance) {
	for _, instance := range instances {
		inst := ts.instances.Get(instance.ID())

		switch instance.State() {
		case provider.StateCreating, provider.StateDeleting,
			provider.StateSuspending, provider.StateResuming:
			if inst != nil {
				inst.Unready()
			}

		case provider.StateSuspended:
			if inst == nil {
				inst, _, _ = ts.createInstanceOrRestore(instance)
				inst.SetNeedsCloudResume()
			}
			inst.Unready()

		case provider.StateRunning:
			var acquisitions []string
			var restored bool
			if inst == nil {
				inst, acquisitions, restored = ts.createInstanceOrRestore(instance)
			}

			upFunc := internal.UpFunc(func(id string, info provider.ConnectInfo, cause fleeting.Cause) error {
				if ts.opts.upFn == nil {
					return nil
				}

				return ts.opts.upFn(ts, UpFuncInstance{
					ID:           id,
					Info:         info,
					Cause:        cause,
					Acquisitions: acquisitions,
					Restored:     restored,
				})
			})

			readyFunc := func(duration time.Duration, err error) {
				if err != nil {
					// release stored acquisitions if the instance failed to ready up
					for _, key := range acquisitions {
						ts.Release(key)
					}

					ts.ratelimit.Failure()
					return
				}

				ts.ratelimit.Success()

				ts.onMC(func(m metrics.Collector) {
					m.TaskInstanceReadinessTimeObserve(duration)
				})
			}

			inst.Prepare(ctx, instance.Cause(), upFunc, readyFunc)

		case provider.StateDeleted, provider.StateTimeout:
			if inst == nil {
				continue
			}

			inst.RemovedExternally()
			ts.instances.Delete(instance.ID())

			ts.mu.Lock()
			for key, acq := range ts.acquisitions {
				if acq.instanceID == instance.ID() {
					ts.opts.logger.Warn("removing orphaned acquisition for deleted instance", "key", key, "instance", instance.ID())
					delete(ts.acquisitions, key)
				}
			}
			ts.mu.Unlock()

			if ts.opts.storage != nil {
				if err := ts.opts.storage.DeleteInstanceState(instance.ID()); err != nil {
					ts.opts.logger.Error("could not delete instance state", "instance", instance.ID(), "err", err)
				}
			}
		}
	}
}

func (ts *taskscaler) desired() int {
	c := ts.provisioner.Capacity()
	slots := ts.instances.Slots()

	ts.mu.Lock()
	pending := ts.pending
	reserved := len(ts.reservations)
	ts.active = ts.schedules.active(time.Now())
	active := ts.active
	ts.mu.Unlock()

	ts.onMC(func(m metrics.Collector) {
		m.MaxUseCountSet(ts.opts.maxUseCount)
		m.MaxTasksPerInstanceSet(ts.opts.capacityPerInstance)

		m.TasksCountSet(metrics.TasksCountIdle, slots.Idle)
		m.TasksCountSet(metrics.TasksCountPending, pending)
		m.TasksCountSet(metrics.TasksCountAcquired, slots.Acquired)
		m.TasksCountSet(metrics.TasksCountReserved, reserved)
		m.TasksCountSet(metrics.TasksCountUnavailable, slots.Unavailable)
		m.TasksCountSet(metrics.TasksCountUnhealthy, slots.Unhealthy)
		m.TasksCountSet(metrics.TasksCountSuspended, slots.Suspended)
	})

	capacityInfo := capacity.CapacityInfo{
		// InstanceCount excludes suspended/suspending instances -- they are not
		// serving workload and should not suppress provisioning of new capacity.
		// This means the taskscaler may request more instances than fleeting can
		// create (suspended instances still count against fleeting's MaxSize),
		// but fleeting silently caps the request. This is the correct behavior:
		// over-requesting is harmless, under-provisioning is not.
		InstanceCount:       c.Creating + c.Running + c.Resuming + c.Requested,
		MaxInstanceCount:    c.Max,
		Acquired:            slots.Acquired,
		Suspended:           slots.Suspended,
		UnavailableCapacity: slots.Unavailable,
		Pending:             pending,
		Reserved:            reserved,
		IdleCount:           active.IdleCount,
		ScaleFactor:         active.ScaleFactor,
		ScaleFactorLimit:    active.ScaleFactorLimit,
		CapacityPerInstance: ts.opts.capacityPerInstance,
	}
	required := capacity.RequiredInstances(capacityInfo)
	ts.opts.logger.Debug("desired info", "required", required, "capacity-info", capacityInfo.String(), "unhealthy", slots.Unhealthy)
	if required != ts.lastRequired {
		ts.opts.logger.Info("required scaling change", "required", required, "capacity-info", capacityInfo.String())
	}
	ts.lastRequired = required
	return required
}

func (ts *taskscaler) scale(n int) {
	ts.onMC(func(m metrics.Collector) {
		m.DesiredInstancesSet(n)
	})

	if n == 0 {
		return
	}

	if n > 0 {
		rateLimitedN := ts.ratelimit.N(n)
		ts.opts.logger.Debug("scale up", "n", n, "rate-limit-n", rateLimitedN)

		if rateLimitedN == 0 {
			delay, newDelay := ts.ratelimit.Delay()
			if delay > 0 && newDelay {
				ts.opts.logger.Warn("backing off scale up due to ready up failures", "backoff", delay)
			}

			return
		}

		if rateLimitedN != n {
			ts.opts.logger.Info("rate limited scale up", "request", n, "limit", rateLimitedN)
		}

		ts.provisioner.Request(rateLimitedN)

		ts.onMC(func(m metrics.Collector) {
			m.ScaleOperationInc(metrics.ScaleOperationUp)
		})

		return
	}

	ts.opts.logger.Debug("scale down", "n", n)

	ts.onMC(func(m metrics.Collector) {
		m.ScaleOperationInc(metrics.ScaleOperationDown)
	})

	ts.mu.Lock()
	active := ts.active
	ts.mu.Unlock()

	for _, instance := range ts.instances.List() {
		if n == 0 {
			break
		}

		if instance.RemoveIfExpired(active.IdleTime) {
			n++
		}
	}
}

func (ts *taskscaler) onMC(mFn func(m metrics.Collector)) {
	if ts.mc != nil {
		mFn(ts.mc)
	}
}

func (ts *taskscaler) MetricsCollector() metrics.Collector {
	return ts.mc
}

func (ts *taskscaler) FleetingMetricsCollector() flmetrics.Collector {
	return ts.opts.fleetingMetricsCollector
}

func (ts *taskscaler) HasCapability(cap provider.Capability) bool {
	return ts.provisioner.HasCapability(cap)
}

func (ts *taskscaler) Suspend(key string) error {
	ts.mu.Lock()
	defer ts.mu.Unlock()

	if !ts.provisioner.HasCapability(provider.CapabilitySuspendResume) {
		return provider.ErrSuspendResumeNotSupported
	}

	acq, ok := ts.acquisitions[key]
	if !ok {
		return fmt.Errorf("acquisition %q not found", key)
	}

	inst := ts.instances.Get(acq.instanceID)
	if inst == nil {
		return fmt.Errorf("instance %q not found for acquisition %q", acq.instanceID, key)
	}

	if err := inst.SuspendSlot(acq.slot, key); err != nil {
		ts.onMC(func(m metrics.Collector) {
			m.TaskOperationInc(metrics.TaskOperationSuspendFailure)
		})
		return fmt.Errorf("suspending slot: %w", err)
	}

	acq.cancelForSuspend()

	ts.onMC(func(m metrics.Collector) {
		m.TaskOperationInc(metrics.TaskOperationSuspend)
	})

	ts.maybeSuspendInstance(inst)

	return nil
}

func (ts *taskscaler) maybeSuspendInstance(inst *internal.Instance) {
	if !ts.provisioner.HasCapability(provider.CapabilitySuspendResume) {
		return
	}

	cap := inst.Capacity()
	if cap.Acquired > 0 {
		return // other active acquisitions remain
	}

	if cap.Suspended == 0 {
		return // no suspended slots, nothing to preserve
	}

	inst.SetNeedsCloudResume()
	inst.RequestSuspend()
}

func (ts *taskscaler) Resume(ctx context.Context, key string) (Acquisition, error) {
	if !ts.provisioner.HasCapability(provider.CapabilitySuspendResume) {
		return nil, provider.ErrSuspendResumeNotSupported
	}

	// Shutdown calls ts.cancel() before resumeWg.Wait(). Gating new Resumes
	// on ts.ctx here prevents a fresh Add(1) from racing with Wait() at
	// counter 0 - which is undefined per sync.WaitGroup.
	select {
	case <-ts.ctx.Done():
		ts.onMC(func(m metrics.Collector) {
			m.TaskOperationInc(metrics.TaskOperationResumeFailure)
		})
		return nil, fmt.Errorf("taskscaler is shutting down")
	default:
	}
	ts.resumeWg.Add(1)
	defer ts.resumeWg.Done()

	// Merge caller ctx with ts.ctx so Shutdown's cancel propagates.
	combinedCtx, cancelCombined := mergeContexts(ctx, ts.ctx)
	defer cancelCombined()

	acq, inst, err := ts.lookupSuspendedAcquisition(key)
	if err != nil {
		ts.onMC(func(m metrics.Collector) {
			m.TaskOperationInc(metrics.TaskOperationResumeFailure)
		})
		return nil, err
	}

	if err := ts.ensureInstanceResumed(combinedCtx, inst); err != nil {
		ts.onMC(func(m metrics.Collector) {
			m.TaskOperationInc(metrics.TaskOperationResumeFailure)
		})
		return nil, err
	}

	acqResult, err := ts.activateResumedAcquisition(key, acq, inst)
	if err != nil {
		ts.onMC(func(m metrics.Collector) {
			m.TaskOperationInc(metrics.TaskOperationResumeFailure)
		})
		return nil, err
	}

	ts.onMC(func(m metrics.Collector) {
		m.TaskOperationInc(metrics.TaskOperationResume)
	})

	return acqResult, nil
}

// lookupSuspendedAcquisition validates that the acquisition exists, its
// instance is still tracked, and the slot is in the suspended state.
func (ts *taskscaler) lookupSuspendedAcquisition(key string) (*acquisition, *internal.Instance, error) {
	ts.mu.Lock()
	defer ts.mu.Unlock()

	acq, ok := ts.acquisitions[key]
	if !ok {
		return nil, nil, fmt.Errorf("acquisition %q not found", key)
	}
	inst := ts.instances.Get(acq.instanceID)
	if inst == nil {
		// Instance was removed (external termination, cloud reclamation).
		// The acquisition was already cleaned up by updates() when the
		// instance transitioned to StateDeleted, so this path is only
		// reachable if the removal raced with this lookup.
		return nil, nil, fmt.Errorf("instance %q not found for acquisition %q", acq.instanceID, key)
	}
	if !inst.IsSlotSuspended(acq.slot) {
		return nil, nil, fmt.Errorf("acquisition %q is not suspended", key)
	}

	return acq, inst, nil
}

// ensureInstanceResumed brings the instance back to a ready state.
//
// If needsCloudResume is set, issues a cloud resume via ResumeAndWait.
// Then waits for the instance to become ready (no-op if already ready).
func (ts *taskscaler) ensureInstanceResumed(ctx context.Context, inst *internal.Instance) error {
	// Check-and-clear inside the callback so concurrent callers share the
	// result via singleflight. If we checked outside, a second caller could
	// observe the flag already cleared, skip flight.Do entirely (never
	// becoming a follower), and race ahead to WaitUntilReady while the
	// leader's cloud resume is still in flight.
	_, _, err := ts.flight.Do(ctx, "resume-"+inst.ID(), func(ctx context.Context) (any, error) {
		if !inst.ClearNeedsCloudResume() {
			return nil, nil
		}
		if err := ts.provisioner.ResumeAndWait(ctx, []string{inst.ID()}); err != nil {
			// Put the instance back to suspended so a retry goes through
			// the full cloud resume path.
			ts.maybeSuspendInstance(inst)
			return nil, fmt.Errorf("cloud resume failed: %w", err)
		}
		return nil, nil
	})
	if err != nil {
		return err
	}

	if !inst.WaitUntilReady(ctx) {
		return fmt.Errorf("instance %q did not become ready after resume: %w", inst.ID(), ctx.Err())
	}

	return nil
}

// activateResumedAcquisition restores the slot and resets the acquisition context.
func (ts *taskscaler) activateResumedAcquisition(key string, acq *acquisition, inst *internal.Instance) (Acquisition, error) {
	ts.mu.Lock()
	defer ts.mu.Unlock()

	// Instance can be removed mid-Resume if fleeting observes the VM gone
	// (cloud deletion, spot reclaim). The caller should fail the job.
	if ts.instances.Get(acq.instanceID) == nil {
		return nil, fmt.Errorf("instance %q was removed during resume", acq.instanceID)
	}

	if err := inst.ResumeSlot(acq.slot, key); err != nil {
		ts.opts.logger.Warn("slot not restored after successful cloud resume", "key", key, "error", err)
		// Cloud resume succeeded but the slot resume failed, leaving the VM
		// running with no active acquisitions. Put it back to suspended so a
		// retry goes through the full cloud resume.
		ts.maybeSuspendInstance(inst)
		return nil, fmt.Errorf("failed to restore slot for acquisition %q: %w", key, err)
	}

	fresh := acq.withRefreshedGroupCtx()
	ts.acquisitions[key] = fresh

	return fresh, nil
}

// mergeContexts returns a context cancelled when either parent is
// cancelled. The cause reflects whichever was cancelled first.
func mergeContexts(caller, lifecycle context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(caller)
	stop := context.AfterFunc(lifecycle, func() {
		cancel(context.Cause(lifecycle))
	})
	return ctx, func() {
		stop()
		cancel(nil)
	}
}
