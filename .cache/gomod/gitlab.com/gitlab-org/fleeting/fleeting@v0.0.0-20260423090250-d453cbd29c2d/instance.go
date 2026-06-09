package fleeting

import (
	"context"
	"sync/atomic"
	"time"

	"gitlab.com/gitlab-org/fleeting/fleeting/provider"
)

// Instance represents a single instance from an instance group.
type Instance interface {
	// ID is the instance's unique ID.
	ID() string

	// State is the instances state: creating, running, suspending, suspended,
	// resuming, deleting.
	State() provider.State

	// Delete marks the instance as ready to be deleted.
	Delete()

	// Suspend marks the instance for pending cloud suspend. The reconcile
	// loop's suspend() step will call the cloud API on the next cycle.
	Suspend()

	// Returns the reason an instance exists:
	// - Preexisted: it was available from when the provisioner started.
	// - Requested:  the instance was requested and fulfilled by Provision().
	// - Unexpected: the instance was provisioned either by a canceled
	//               Provision() call or it was created out-of-band.
	Cause() Cause

	// Deprecated: Use WaitForState(ctx, provider.StateRunning) instead.
	ReadyWait(context.Context) bool

	// WaitForState blocks until the instance reaches the target state,
	// the provisioner shuts down, or the context is cancelled.
	// Returns true if the instance is in the target state.
	WaitForState(ctx context.Context, target provider.State) bool

	// ConnectInfo returns additional information about an instance, useful
	// for creating a connection. ConnectInfo can perform non-idempotent
	// setup on the instance and should ideally only ever be called once.
	//
	// It is up to the caller to cache the info returned.
	ConnectInfo(context.Context) (provider.ConnectInfo, error)

	// Heartbeat returns true if the instance is healthy
	Heartbeat(context.Context) error

	RequestedAt() time.Time
	ProvisionedAt() time.Time
	UpdatedAt() time.Time
	DeletedAt() time.Time
}

type Cause string

const (
	CausePreexisted Cause = "preexisted"
	CauseRequested  Cause = "requested"
	CauseUnexpected Cause = "unexpected"
)

type instance struct {
	id            string
	provisioner   *Provisioner
	state         provider.State
	cause         Cause
	missedUpdates int64
	removing      bool
	suspending    bool

	requestedAt   time.Time
	provisionedAt time.Time
	updatedAt     time.Time
	deletedAt     time.Time
	suspendedAt   time.Time

	stateChanged atomic.Pointer[chan struct{}]
}

func newInstance(id string, p *Provisioner, state provider.State) *instance {
	inst := &instance{
		id:            id,
		provisioner:   p,
		state:         state,
		provisionedAt: time.Now(),
		updatedAt:     time.Now(),
	}
	ch := make(chan struct{})
	inst.stateChanged.Store(&ch)
	return inst
}

func (i *instance) ID() string {
	return i.id
}

func (i *instance) State() provider.State {
	i.provisioner.mu.Lock()
	defer i.provisioner.mu.Unlock()

	return i.state
}

func (i *instance) Cause() Cause {
	return i.cause
}

func (i *instance) Delete() {
	i.provisioner.mu.Lock()
	defer i.provisioner.mu.Unlock()

	i.removing = true
}

func (i *instance) Suspend() {
	i.provisioner.mu.Lock()
	defer i.provisioner.mu.Unlock()

	i.suspending = true
}

// Deprecated: Use WaitForState(ctx, provider.StateRunning) instead.
func (i *instance) ReadyWait(ctx context.Context) bool {
	return i.WaitForState(ctx, provider.StateRunning)
}

// WaitForState blocks until the instance reaches the target state, the
// provisioner shuts down, or the context is cancelled.
// Returns true if the instance is in the target state.
//
// Internally, each state transition closes a broadcast channel and replaces
// it with a new one (see notifyStateChanged). This method loops: check state,
// and if it does not match, block on the current channel until the next
// transition, then re-check.
func (i *instance) WaitForState(ctx context.Context, target provider.State) bool {
	for {
		ch := *i.stateChanged.Load()

		// Check before blocking: the instance may already be in the target
		// state, and no further transitions may occur.
		if i.State() == target {
			return true
		}

		select {
		case <-ch:
			// Some state transition occurred; loop back to re-check.
			continue
		case <-i.provisioner.closed:
		case <-ctx.Done():
		}
		return i.State() == target
	}
}

func (i *instance) ConnectInfo(ctx context.Context) (provider.ConnectInfo, error) {
	return i.provisioner.group.ConnectInfo(ctx, i.id)
}

func (i *instance) Heartbeat(ctx context.Context) error {
	return i.provisioner.group.Heartbeat(ctx, i.id)
}

func (i *instance) RequestedAt() time.Time {
	return i.requestedAt
}

func (i *instance) ProvisionedAt() time.Time {
	return i.provisionedAt
}

func (i *instance) UpdatedAt() time.Time {
	i.provisioner.mu.Lock()
	defer i.provisioner.mu.Unlock()

	return i.updatedAt
}

func (i *instance) DeletedAt() time.Time {
	i.provisioner.mu.Lock()
	defer i.provisioner.mu.Unlock()

	return i.deletedAt
}

// notifyStateChanged wakes all WaitForState callers by closing the current
// broadcast channel and replacing it with a fresh one. Must be called under
// provisioner.mu whenever inst.state changes.
func (i *instance) notifyStateChanged() {
	newCh := make(chan struct{})
	old := i.stateChanged.Swap(&newCh)
	close(*old)
}
