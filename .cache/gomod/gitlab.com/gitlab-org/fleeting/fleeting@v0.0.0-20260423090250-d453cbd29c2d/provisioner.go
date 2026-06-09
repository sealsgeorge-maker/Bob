package fleeting

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/hashicorp/go-hclog"

	"gitlab.com/gitlab-org/fleeting/fleeting/metrics"
	"gitlab.com/gitlab-org/fleeting/fleeting/provider"
)

type Provisioner struct {
	log   hclog.Logger
	group provider.InstanceGroup
	opts  options
	info  provider.ProviderInfo

	mu        sync.Mutex
	request   []request            // requests for new instances
	pending   []request            // inflight requests
	updated   []Instance           // instances updated in the last cycle
	instances map[string]*instance // current instances, reconciled with instance group

	closed   chan struct{}
	shutdown func()

	mc metrics.Collector
}

var (
	ErrMaxSizeExceedsInstanceGroupMax = errors.New("max size option exceeds instance group's max size")
)

type request struct {
	requestedAt time.Time
}

func Init(ctx context.Context, log hclog.Logger, group provider.InstanceGroup, opts ...Option) (*Provisioner, error) {
	if log == nil {
		log = hclog.Default()
	}

	a := &Provisioner{
		log:       log,
		group:     group,
		closed:    make(chan struct{}),
		instances: make(map[string]*instance),
	}

	err := loadOptions(&a.opts, opts)
	if err != nil {
		return nil, fmt.Errorf("option: %w", err)
	}

	if err := validateConnectorConfig(log, &a.opts.settings.ConnectorConfig); err != nil {
		return nil, err
	}

	a.info, err = group.Init(ctx, log, a.opts.settings)
	if err != nil {
		return nil, fmt.Errorf("instance group init: %w", err)
	}

	log.Info("plugin initialized", "version", a.info.Version, "build info", a.info.BuildInfo)

	if a.opts.maxSize > a.info.MaxSize {
		return nil, fmt.Errorf("%w: %d > %d", ErrMaxSizeExceedsInstanceGroupMax, a.opts.maxSize, a.info.MaxSize)
	}

	if a.opts.maxSize > 0 {
		a.info.MaxSize = a.opts.maxSize
	}

	a.log = a.log.With("group", a.info.ID)

	a.mc = metrics.Init(a.opts.metricsCollector, a.info.MaxSize)

	// attempt to reconcile
	for i := 0; i < 5; i++ {
		err = a.reconcile(ctx, true)
		if err == nil {
			break
		}
		time.Sleep(a.opts.updateIntervalWhenExpecting)
	}
	if err != nil {
		return nil, fmt.Errorf("reconciling with instance group: %w", err)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	ctx, cancel := context.WithCancel(context.Background())
	a.shutdown = cancel

	go func() {
		defer cancel()

		for {
			start := time.Now()

			a.removal(ctx)
			err := a.reconcile(ctx, false)
			// only provision if we're up-to-date
			if err == nil {
				a.suspend(ctx)
				a.provision(ctx)
			} else {
				log.Error("reconcile", "err", err)
			}

			a.onMC(func(mc metrics.Collector) {
				c := a.Capacity()

				mc.MaxInstancesSet(c.Max)
				mc.InstancesCountSet(metrics.InstanceCountRequested, c.Requested-c.Pending)
				mc.InstancesCountSet(metrics.InstanceCountPending, c.Pending)
				mc.InstancesCountSet(metrics.InstanceCountCreating, c.Creating)
				mc.InstancesCountSet(metrics.InstanceCountRunning, c.Running)
				mc.InstancesCountSet(metrics.InstanceCountSuspending, c.Suspending)
				mc.InstancesCountSet(metrics.InstanceCountSuspended, c.Suspended)
				mc.InstancesCountSet(metrics.InstanceCountResuming, c.Resuming)
				mc.InstancesCountSet(metrics.InstanceCountDeleting, c.Deleting)
			})

			if ctx.Err() != nil {
				return
			}

			// wait until we can update next
			a.wait(start)
		}
	}()

	return a, nil
}

// Shutdown shuts down the provisioner.
//
// This function blocks until either all instances marked for deletion enter
// their delation state, the context is canceled or ShutdownDeletionRetries is
// exceeded.
func (a *Provisioner) Shutdown(ctx context.Context) {
	select {
	case <-a.closed:
		return
	default:
		close(a.closed)
	}

	a.log.Info("received shutdown signal; stopping provisioner")
	a.shutdown()

	// Drain pending suspends before removal loop
	a.suspend(ctx)

	// request deletions
	for i := 0; i < a.opts.shutdownDeletionRetries && a.removal(ctx) > 0 && ctx.Err() == nil; i++ {
		time.Sleep(a.opts.shutdownDeletionInterval)

		a.log.With("loop", i).Info("running provisioner's shutdown reconcile")
		a.reconcile(ctx, false)
	}

	logger := a.log
	if err := a.group.Shutdown(ctx); err != nil {
		logger = logger.With("err", err)
	}

	logger.Info("provisioner shutdown completed")
}

// Request requests new instances to be created. Multiple calls to Request will
// be coalesced and if the Instance Group supports it, will be performed in a
// single request.
//
// Any requests that exceed Instance Group capacity will be queued.
func (a *Provisioner) Request(n int) {
	select {
	case <-a.closed:
		return
	default:
	}

	req := make([]request, 0, n)
	for i := 0; i < n; i++ {
		req = append(req, request{requestedAt: time.Now()})
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.request = append(a.request, req...)
}

// Instances returns all instances the provisioner is aware of, including those
// in transitional states (creating, running, suspending, suspended, resuming, deleting).
//
// It does not return pending requests for a new instance or pending requests
// for deletions of instances. Use Capacity() to get inflight request data.
//
// The information returned can be out-of-date if an Instance Group update
// cannot or has not yet updated.
func (a *Provisioner) Instances() []Instance {
	a.mu.Lock()
	defer a.mu.Unlock()

	instances := make([]Instance, 0, len(a.instances))
	for _, inst := range a.instances {
		instances = append(instances, inst)
	}

	return instances
}

type Capacity struct {
	Creating   int // number of instances being created
	Running    int // number of instances running
	Suspending int // number of instances transitioning to suspended
	Suspended  int // number of instances suspended
	Resuming   int // number of instances transitioning to running
	Deleting   int // number of instances being deleted
	Requested  int // number of instances that will or have been requested
	Pending    int // number of instances that have been requested but are pending response
	Max        int // maximum number of instances allowed by the instance group
}

// Capacity returns the current count of instances, those requested and
// max capacity.
func (a *Provisioner) Capacity() Capacity {
	a.mu.Lock()
	defer a.mu.Unlock()

	c := Capacity{
		Requested: len(a.request) + len(a.pending),
		Pending:   len(a.pending),
		Max:       a.info.MaxSize,
	}

	for _, inst := range a.instances {
		if !inst.deletedAt.IsZero() {
			c.Deleting++
			continue
		}

		if inst.removing {
			// Marked for removal but Decrease not yet called or confirmed.
			// Without this, a removing instance in StateRunning or
			// StateSuspended would be counted under its current state,
			// misleading the scaler into thinking it is still available.
			c.Deleting++
			continue
		}

		switch inst.state {
		case provider.StateCreating:
			c.Creating++
		case provider.StateRunning:
			c.Running++
		case provider.StateSuspending:
			c.Suspending++
		case provider.StateSuspended:
			c.Suspended++
		case provider.StateResuming:
			c.Resuming++
		case provider.StateDeleting:
			c.Deleting++
		}
	}

	return c
}

func (a *Provisioner) reconcile(ctx context.Context, init bool) error {
	a.log.With("init", init).Debug("running reconcile()")

	a.onMC(func(mc metrics.Collector) {
		mc.InternalOperationInc(metrics.InternalOperationReconcile)
	})

	updateStart := time.Now()

	err := a.group.Update(ctx, func(id string, state provider.State) {
		a.mu.Lock()
		defer a.mu.Unlock()

		inst, ok := a.instances[id]
		if !ok {
			switch state {
			// never add newly added deleted/timeout instance
			case provider.StateDeleted, provider.StateTimeout:
				return
			}

			inst := newInstance(id, a, state)
			a.instances[id] = inst
			a.update(inst)

			switch {
			case init:
				inst.cause = CausePreexisted
			default:
				if len(a.pending) == 0 {
					inst.cause = CauseUnexpected
				} else {
					inst.cause = CauseRequested
				}
			}

			a.log.Info("instance discovery", "id", id, "state", state, "cause", inst.Cause())

			if len(a.pending) > 0 {
				inst.requestedAt = a.pending[0].requestedAt
				a.pending = a.pending[1:]
			}

			a.onMC(func(mc metrics.Collector) {
				mc.InstanceOperationInc(metrics.InstanceOperationCreate)
				mc.InstanceCreationTimeObserve(inst.provisionedAt.Sub(inst.requestedAt))
			})

			if state == provider.StateRunning {
				a.onMC(func(mc metrics.Collector) {
					mc.InstanceIsRunningTimeObserve(inst.provisionedAt.Sub(inst.requestedAt))
				})
			}
			// No notifyStateChanged call needed for new instances:
			// WaitForState checks state before blocking, so callers
			// waiting for a state the instance already has return
			// immediately. Callers waiting for a different state will
			// block on the open channel and be woken on the next
			// state transition in the "existing instance" branch below.

			return
		}

		if state != inst.state {
			a.log.Info("instance update", "id", id, "state", state)
			inst.state = state

			inst.notifyStateChanged()

			switch state {
			case provider.StateSuspending, provider.StateSuspended:
				// Cloud confirms the suspend transition -- clear the flag.
				// Handles the edge case where group.Suspend() succeeded but
				// the instance wasn't in the succeeded list (partial failure
				// reporting), preventing a leaked flag and perpetual fast-polling.
				inst.suspending = false
			case provider.StateRunning:
				a.onMC(func(mc metrics.Collector) {
					mc.InstanceIsRunningTimeObserve(inst.provisionedAt.Sub(inst.requestedAt))
				})
			}
			a.update(inst)
		}
		inst.updatedAt = time.Now()
		inst.missedUpdates = 0
	})

	if err != nil {
		return err
	}

	a.prune(updateStart)
	a.notify()

	return nil
}

func (a *Provisioner) removal(ctx context.Context) int {
	a.log.Debug("running removal()")

	a.onMC(func(mc metrics.Collector) {
		mc.InternalOperationInc(metrics.InternalOperationRemoval)
	})

	var deletion []string

	// only instances that are "active" (in a.instances) are continued to be
	// scheduled for deletion. This prevents us from continuously trying to
	// remove an instance that has been pruned.
	a.mu.Lock()
	for _, inst := range a.instances {
		switch inst.state {
		case provider.StateDeleting, provider.StateDeleted, provider.StateTimeout:
			continue
		}

		// retry deletions if request appears to have had no affect.
		if inst.removing && time.Since(inst.deletedAt) > a.opts.deletionRetryInterval {
			deletion = append(deletion, inst.ID())
		}
	}
	a.mu.Unlock()

	if len(deletion) > 0 {
		a.log.With("amount", len(deletion)).Info("decreasing instances")

		succeeded, err := a.group.Decrease(ctx, deletion)
		if err != nil {
			a.log.Error("decreasing instances", "err", err)
		}

		a.mu.Lock()
		for _, id := range succeeded {
			if inst, ok := a.instances[id]; ok {
				inst.deletedAt = time.Now()
			}
		}
		a.mu.Unlock()
	}

	return len(deletion)
}

// suspend processes pending suspend requests. Instances with suspending=true
// and state=StateRunning are sent to group.Suspend(), gated by suspendRetryInterval
// to avoid hammering the provider on repeated failures. Failed instances keep
// suspending=true for retry on the next cycle after the interval elapses.
func (a *Provisioner) suspend(ctx context.Context) {
	if !a.HasCapability(provider.CapabilitySuspendResume) {
		return
	}

	a.mu.Lock()
	var toSuspend []string
	for _, inst := range a.instances {
		if inst.suspending && inst.state == provider.StateRunning && time.Since(inst.suspendedAt) > a.opts.suspendRetryInterval {
			toSuspend = append(toSuspend, inst.ID())
		}
	}
	a.mu.Unlock()

	if len(toSuspend) == 0 {
		return
	}

	a.log.Info("suspending instances", "amount", len(toSuspend))

	succeeded, err := a.group.Suspend(ctx, toSuspend)
	if err != nil {
		a.log.Error("failed to suspend instances", "err", err)
	}

	// Update suspendedAt for all attempted instances to gate retries.
	a.mu.Lock()
	for _, id := range toSuspend {
		if inst, ok := a.instances[id]; ok {
			inst.suspendedAt = time.Now()
		}
	}
	// Clear suspending only for instances that succeeded.
	// Failed ones keep the flag set for retry on the next cycle.
	for _, id := range succeeded {
		if inst, ok := a.instances[id]; ok {
			inst.suspending = false
		}
	}
	a.mu.Unlock()

	a.onMC(func(mc metrics.Collector) {
		for range succeeded {
			mc.InstanceOperationInc(metrics.InstanceOperationSuspend)
		}
	})
}

func (a *Provisioner) provision(ctx context.Context) {
	a.log.Debug("running provision()")

	a.onMC(func(mc metrics.Collector) {
		mc.InternalOperationInc(metrics.InternalOperationProvision)
	})

	var demand int

	a.mu.Lock()
	{
		demand = len(a.request)
		capacity := a.info.MaxSize - len(a.pending) - len(a.instances)
		if demand > capacity {
			demand = capacity
		}
	}
	a.mu.Unlock()

	if demand <= 0 {
		return
	}

	a.log.With("amount", demand).Info("increasing instances")

	added, err := a.group.Increase(ctx, demand)

	increaseLog := a.log.With("num_requested", demand, "num_successful", added)
	increaseLog.Info("increasing instances response")

	if err != nil {
		increaseLog.Error("increasing instances failure", "err", err)
	}
	if added > demand {
		increaseLog.Error("provider increased instances beyond those requested")
	}

	if added <= 0 {
		return
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.pending = append(a.pending, a.request[:added]...)
	a.request = a.request[added:]

	a.log.Info("increase update", "pending", added, "total_pending", len(a.pending), "requesting", len(a.request))
}

func (a *Provisioner) prune(updateStart time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()

	timeNow := time.Now()

	for id := range a.instances {
		inst := a.instances[id]

		switch inst.state {
		// if a provider sets an instance to deleted
		// or timeout, it's removed from the list
		case provider.StateDeleted, provider.StateTimeout:
			lifetime := timeNow.Sub(inst.provisionedAt)

			a.log.Info("instance pruned", "id", id, "lifetime", lifetime)

			delete(a.instances, id)

			a.onMC(func(mc metrics.Collector) {
				mc.InstanceOperationInc(metrics.InstanceOperationDelete)
				mc.InstanceDeletionTimeObserve(timeNow.Sub(inst.deletedAt))
				mc.InstanceLifeDurationObserve(lifetime)
			})

			continue
		}

		// We detect if an instance has "disappeared" from the latest update we received
		// by checking if its updatedAt time is older than the last update we had.
		//
		// If the instance's state was already "deleting" or we'd requested it to be removed,
		// we move this to the "deleted" state and assume it was successfully removed.
		//
		// If the instance's state was anything else, we increment a "missed updated"
		// counter, and move the state to "timeout" after it's been missed 5 times
		// and remove the instance from the instances list.
		if inst.updatedAt.Before(updateStart) {
			if inst.state == provider.StateDeleting || inst.removing {
				lifetime := timeNow.Sub(inst.provisionedAt)

				a.log.Info("instance pruned", "id", id, "lifetime", lifetime)

				inst.state = provider.StateDeleted
				inst.updatedAt = time.Now()
				inst.notifyStateChanged()

				delete(a.instances, id)

				a.onMC(func(mc metrics.Collector) {
					mc.InstanceOperationInc(metrics.InstanceOperationDelete)
					mc.InstanceDeletionTimeObserve(timeNow.Sub(inst.deletedAt))
					mc.InstanceLifeDurationObserve(lifetime)
				})

				a.update(inst)
				continue
			}

			inst.missedUpdates++

			a.onMC(func(mc metrics.Collector) {
				mc.MissedUpdateInc()
			})

			if inst.missedUpdates > 5 {
				lifetime := timeNow.Sub(inst.provisionedAt)

				a.log.Warn("instance pruned", "id", id, "missed_updates", inst.missedUpdates, "last_updated_at", inst.updatedAt, "lifetime", lifetime)

				inst.state = provider.StateTimeout
				inst.notifyStateChanged()
				delete(a.instances, id)

				a.onMC(func(mc metrics.Collector) {
					mc.InstanceOperationInc(metrics.InstanceOperationDelete)
					mc.InstanceDeletionTimeObserve(timeNow.Sub(inst.deletedAt))
					mc.InstanceLifeDurationObserve(lifetime)
				})

				a.update(inst)
			}
		}
	}
}

func (a *Provisioner) update(inst Instance) {
	if a.opts.subscriber == nil {
		return
	}

	a.updated = append(a.updated, inst)
}

func (a *Provisioner) notify() {
	if a.opts.subscriber == nil {
		return
	}

	a.mu.Lock()
	updated := make([]Instance, len(a.updated))
	copy(updated, a.updated)
	a.updated = a.updated[:0]
	a.mu.Unlock()

	a.opts.subscriber(updated)
}

// wait waits until we've exceeded the optimal update interval.
func (a *Provisioner) wait(start time.Time) {
	// we sleep at a small interval because the optimal update
	// interval can fluctuate as we move from not expecting state
	// changes to suddenly expecting them.
	for time.Since(start) < a.optimalUpdateInterval() {
		max := a.opts.updateIntervalWhenExpecting
		if max > time.Second {
			max = time.Second
		}
		time.Sleep(max)
	}
}

func (a *Provisioner) optimalUpdateInterval() time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()

	if len(a.request) > 0 || len(a.pending) > 0 {
		return a.opts.updateIntervalWhenExpecting
	}

	for _, inst := range a.instances {
		if inst.removing || inst.suspending {
			return a.opts.updateIntervalWhenExpecting
		}
		switch inst.state {
		case provider.StateRunning, provider.StateSuspended:
			// Stable states -- slow poll is fine
		default:
			// Transitional states (Creating, Suspending, Resuming, Deleting) -- poll fast
			return a.opts.updateIntervalWhenExpecting
		}
	}

	return a.opts.updateInterval
}

// HasCapability returns true if the underlying provider declared the given capability.
func (a *Provisioner) HasCapability(cap provider.Capability) bool {
	for _, c := range a.info.Capabilities {
		if c == cap {
			return true
		}
	}
	return false
}

// Suspend requests the provider to suspend the given instances.
// Only instances in StateRunning, StateSuspending, or StateSuspended are
// forwarded to the plugin; others are silently skipped. This initiates
// the suspension but does not wait for the state change.
func (a *Provisioner) Suspend(ctx context.Context, instances []string) ([]string, error) {
	if !a.HasCapability(provider.CapabilitySuspendResume) {
		return nil, provider.ErrSuspendResumeNotSupported
	}

	a.mu.Lock()
	var valid []string
	for _, id := range instances {
		inst, ok := a.instances[id]
		if !ok {
			continue
		}
		switch inst.state {
		case provider.StateRunning, provider.StateSuspending, provider.StateSuspended:
			valid = append(valid, id)
		}
	}
	a.mu.Unlock()

	if len(valid) == 0 {
		return nil, nil
	}

	succeeded, err := a.group.Suspend(ctx, valid)
	a.onMC(func(mc metrics.Collector) {
		for range succeeded {
			mc.InstanceOperationInc(metrics.InstanceOperationSuspend)
		}
	})
	return succeeded, err
}

// Resume requests the provider to resume the given instances.
// Only instances in StateSuspended or StateResuming are forwarded to the
// plugin; others are silently skipped. This initiates the resumption but
// does not wait for the state change; use ResumeAndWait for that.
func (a *Provisioner) Resume(ctx context.Context, instances []string) ([]string, error) {
	if !a.HasCapability(provider.CapabilitySuspendResume) {
		return nil, provider.ErrSuspendResumeNotSupported
	}

	a.mu.Lock()
	var valid []string
	for _, id := range instances {
		inst, ok := a.instances[id]
		if ok && (inst.state == provider.StateSuspended || inst.state == provider.StateResuming) {
			valid = append(valid, id)
		}
	}
	a.mu.Unlock()

	if len(valid) == 0 {
		return nil, nil
	}

	succeeded, err := a.group.Resume(ctx, valid)
	a.onMC(func(mc metrics.Collector) {
		for range succeeded {
			mc.InstanceOperationInc(metrics.InstanceOperationResume)
		}
	})
	return succeeded, err
}

// ResumeAndWait resumes suspended instances and blocks until they reach StateRunning.
//
// Precondition: callers must only pass instances that have been suspended or are
// in the process of being suspended (via Suspend or the reconcile loop's suspend step).
// Passing an instance that was never suspended will block until the suspend wait
// timeout (see WithResumeWaitForSuspendedTimeout) and then return an error.
//
// Instances that are still transitioning to suspended (StateRunning with a pending
// suspend, or StateSuspending) are waited on via WaitForState before issuing the
// cloud resume. This handles the async gap where a Suspend call has been made but
// the reconcile loop hasn't observed the state change yet.
//
// Returns an error if the context is cancelled, any instance is being deleted,
// the suspend wait timeout is exceeded, or the provisioner shuts down before all
// instances are ready.
func (a *Provisioner) ResumeAndWait(ctx context.Context, instances []string) error {
	if !a.HasCapability(provider.CapabilitySuspendResume) {
		return provider.ErrSuspendResumeNotSupported
	}

	type tracked struct {
		id   string
		inst *instance
	}

	var found []tracked

	a.mu.Lock()
	var resumeErr error
	for _, id := range instances {
		inst, ok := a.instances[id]
		if !ok {
			continue
		}
		if inst.removing || inst.state == provider.StateDeleting || inst.state == provider.StateDeleted {
			resumeErr = fmt.Errorf("instance %q is being deleted, cannot resume", id)
			break
		}
		found = append(found, tracked{id: id, inst: inst})
	}
	a.mu.Unlock()
	if resumeErr != nil {
		return resumeErr
	}

	// Wait for instances to reach suspended state if needed, bounded by
	// the suspend wait timeout to avoid blocking forever if an instance
	// was never actually suspended.
	suspendCtx, suspendCancel := context.WithTimeout(ctx, a.opts.resumeWaitForSuspendedTimeout)
	defer suspendCancel()

	for _, t := range found {
		state := t.inst.State()
		needsWait := state != provider.StateSuspended && state != provider.StateResuming
		if needsWait {
			if !t.inst.WaitForState(suspendCtx, provider.StateSuspended) {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return fmt.Errorf("instance %q did not reach suspended state within %s", t.id, a.opts.resumeWaitForSuspendedTimeout)
			}
		}
	}

	// Collect instances that need a cloud resume call.
	var needsResume []string
	for _, t := range found {
		state := t.inst.State()
		if state == provider.StateSuspended || state == provider.StateResuming {
			needsResume = append(needsResume, t.id)
		}
	}

	if len(needsResume) > 0 {
		if _, err := a.Resume(ctx, needsResume); err != nil {
			return err
		}
	}

	// Wait for all instances to become ready (StateRunning).
	for _, t := range found {
		if !t.inst.WaitForState(ctx, provider.StateRunning) {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("instance %q did not become ready", t.id)
		}
	}

	return nil
}

func (a *Provisioner) onMC(mFn func(mc metrics.Collector)) {
	if a.mc != nil {
		mFn(a.mc)
	}
}
