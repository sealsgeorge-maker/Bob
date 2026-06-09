package fleeting

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/go-hclog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	dummy "gitlab.com/gitlab-org/fleeting/fleeting/plugin/fleeting-plugin-dummy"
	"gitlab.com/gitlab-org/fleeting/fleeting/provider"
)

func TestProvisionLimits(t *testing.T) {
	tests := []struct {
		knownSize     int
		knownState    provider.State
		expectedSize  int
		maxSize       int
		provisionSize int
	}{
		{1, provider.StateTimeout, 3, 3, 3},
		{1, provider.StateDeleted, 3, 3, 3},
		{1, provider.StateDeleting, 3, 3, 3},
		{1, provider.StateCreating, 3, 3, 3},
		{1, provider.StateCreating, 3, 3, 10},
		{2, provider.StateCreating, 3, 3, 10},
		{5, provider.StateRunning, 5, 10, 10},
		{5, provider.StateRunning, 5, 10, 10},
		{4, provider.StateRunning, 10, 10, 10},
	}

	for _, tc := range tests {
		name := fmt.Sprintf(
			"%d known (%s), expected %d/%d after provisioning %d",
			tc.knownSize,
			tc.knownState,
			tc.expectedSize,
			tc.maxSize,
			tc.provisionSize,
		)

		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			group := &dummy.InstanceGroup{MaxSize: tc.maxSize}

			for i := 0; i < tc.knownSize; i++ {
				group.AddInstance(tc.knownState)
			}

			provisioner, err := Init(
				ctx,
				nil,
				group,
				WithUpdateInterval(time.Nanosecond),
				WithUpdateIntervalWhenExpecting(time.Nanosecond),
			)
			if err != nil {
				t.Fatal(err)
			}
			defer provisioner.Shutdown(ctx)

			provisioner.Request(tc.provisionSize)

			// Synchronous first check mirrors the original polling loop: with
			// a nanosecond reconcile interval, some cases only hit the
			// expected count transiently at t~0 (before reconcile grows the
			// fleet past it), and Eventually's goroutine-based first check
			// can arrive a few microseconds too late.
			if len(provisioner.Instances()) != tc.expectedSize {
				require.Eventually(t, func() bool {
					return len(provisioner.Instances()) == tc.expectedSize
				}, 500*time.Millisecond, 10*time.Millisecond,
					"expected %d instances, got %d", tc.expectedSize, len(provisioner.Instances()))
			}
		})
	}
}

func TestInstanceReady(t *testing.T) {
	ctx := t.Context()
	group := &dummy.InstanceGroup{}
	group.AddInstance(provider.StateRunning)
	group.AddInstance(provider.StateCreating)
	group.AddInstance(provider.StateDeleting)

	provisioner, err := Init(
		ctx,
		nil,
		group,
		WithUpdateInterval(time.Nanosecond),
		WithUpdateIntervalWhenExpecting(time.Nanosecond),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer provisioner.Shutdown(ctx)

	instances := provisioner.Instances()
	if len(instances) != 3 {
		t.Fatal("expected 3 instances")
	}

	for _, inst := range instances {
		func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()

			switch inst.State() {
			case provider.StateRunning:
				if !inst.WaitForState(ctx, provider.StateRunning) {
					t.Error("expected running instance to be ready")
				}

			case provider.StateCreating:
				time.AfterFunc(500*time.Millisecond, func() {
					group.SetInstanceState(inst.ID(), provider.StateRunning)
				})

				if !inst.WaitForState(ctx, provider.StateRunning) {
					t.Error("expected creating instance to be ready after setting state")
				}

			case provider.StateDeleting:
				if inst.WaitForState(ctx, provider.StateRunning) {
					t.Error("expected deleting instance to never be ready")
				}
			}
		}()
	}
}

func TestInstancePrune(t *testing.T) {
	tests := map[string]struct {
		before     func(*dummy.InstanceGroup, Instance)
		waitFor    provider.State
		after      func(*dummy.InstanceGroup, Instance)
		finalState provider.State
	}{
		"creating->timeout": {
			before: func(group *dummy.InstanceGroup, inst Instance) {
				group.RemoveInstance(inst.ID())
			},
			waitFor:    provider.StateTimeout,
			finalState: provider.StateTimeout,
		},
		"creating->deleting": {
			before: func(group *dummy.InstanceGroup, inst Instance) {
				inst.Delete()
			},
			waitFor: provider.StateDeleting,
			after: func(group *dummy.InstanceGroup, inst Instance) {
				group.RemoveInstance(inst.ID())
			},
			finalState: provider.StateDeleted,
		},
		"provider set deleted": {
			before: func(group *dummy.InstanceGroup, inst Instance) {
				group.SetInstanceState(inst.ID(), provider.StateDeleted)
			},
			waitFor:    provider.StateDeleted,
			finalState: provider.StateDeleted,
		},
		"provider set timeout": {
			before: func(group *dummy.InstanceGroup, inst Instance) {
				group.SetInstanceState(inst.ID(), provider.StateTimeout)
			},
			waitFor:    provider.StateTimeout,
			finalState: provider.StateTimeout,
		},
	}

	for tn, tc := range tests {
		t.Run(tn, func(t *testing.T) {
			ctx := t.Context()
			group := &dummy.InstanceGroup{}

			provisioner, err := Init(
				ctx,
				nil,
				group,
				WithUpdateInterval(time.Nanosecond),
				WithUpdateIntervalWhenExpecting(time.Nanosecond),
			)
			if err != nil {
				t.Fatal(err)
			}
			defer provisioner.Shutdown(ctx)

			provisioner.Request(1)
			waitForProvisionerLen(t, provisioner, 1)
			inst := provisioner.Instances()[0]

			if tc.before != nil {
				tc.before(group, inst)
			}

			// Wait until the instance is observed in tc.waitFor, or until it has
			// already moved past to tc.finalState (rapid transitions may skip
			// through waitFor between polls). The authoritative assertion is on
			// finalState below.
			assert.Eventually(t, func() bool {
				s := inst.State()
				return s == tc.waitFor || s == tc.finalState
			}, 10*time.Second, 10*time.Millisecond)

			if tc.after != nil {
				tc.after(group, inst)
			}

			waitForProvisionerLen(t, provisioner, 0)

			if inst.State() != tc.finalState {
				t.Errorf("expected instance to have state %q", tc.finalState)
			}
		})
	}
}

func TestInstanceCause(t *testing.T) {
	ctx := t.Context()
	group := &dummy.InstanceGroup{}
	group.AddInstance(provider.StateRunning)

	provisioner, err := Init(
		ctx,
		nil,
		group,
		WithUpdateInterval(time.Nanosecond),
		WithUpdateIntervalWhenExpecting(time.Nanosecond),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer provisioner.Shutdown(ctx)

	provisioner.Request(1)
	group.AddInstance(provider.StateDeleting)

	waitForProvisionerLen(t, provisioner, 3)

	for _, inst := range provisioner.Instances() {
		switch inst.Cause() {
		case CausePreexisted:
			if inst.State() != provider.StateRunning {
				t.Errorf("expected preexisting instance to be running, got %s", inst.State())
			}
		case CauseRequested:
			// With auto-advance, requested instances reach StateRunning
			if inst.State() != provider.StateRunning {
				t.Errorf("expected requested instance to be running, got %s", inst.State())
			}
		case CauseUnexpected:
			if inst.State() != provider.StateDeleting {
				t.Errorf("expected unexpected instance to be deleting, got %s", inst.State())
			}
		}
	}
}

func TestSubscription(t *testing.T) {
	ctx := t.Context()
	group := &dummy.InstanceGroup{}
	group.AddInstance(provider.StateCreating)
	group.AddInstance(provider.StateCreating)
	group.AddInstance(provider.StateCreating)

	instances := make(chan Instance, 3)
	provisioner, err := Init(
		ctx,
		nil,
		group,
		WithUpdateInterval(time.Nanosecond),
		WithUpdateIntervalWhenExpecting(time.Nanosecond),
		WithSubscriber(func(insts []Instance) {
			for _, inst := range insts {
				instances <- inst
			}
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer provisioner.Shutdown(ctx)

	waitForProvisionerLen(t, provisioner, 3)

	var required []Instance
	waitCtx, waitCancel := context.WithTimeout(ctx, 5*time.Second)
	defer waitCancel()

	for {
		select {
		case <-waitCtx.Done():
		case instance := <-instances:
			required = append(required, instance)
			continue
		}
		break
	}

	if len(required) != 3 {
		t.Errorf("expected 3 instances, got %d", len(required))
	}
}

func TestShutdown(t *testing.T) {
	ctx := t.Context()
	group := &dummy.InstanceGroup{AsyncTransitions: true}

	provisioner, err := Init(
		ctx,
		nil,
		group,
		WithUpdateInterval(time.Nanosecond),
		WithUpdateIntervalWhenExpecting(time.Nanosecond),
		WithDeletionRetryInterval(0),
		WithShutdownDeletionInterval(50*time.Millisecond),
		WithShutdownDeletionRetries(10),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer provisioner.Shutdown(ctx)

	provisioner.Request(1)
	waitForProvisionerLen(t, provisioner, 1)

	inst := provisioner.Instances()[0]
	inst.Delete()

	time.AfterFunc(1*time.Second, func() {
		group.SetInstanceState(inst.ID(), provider.StateDeleting)
	})
	provisioner.Shutdown(ctx)

	provisioner.Request(1)
	if len(provisioner.request) > 0 {
		t.Errorf("expected 0 request length, got %d", len(provisioner.request))
	}
}

func TestRunPlugin(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()

	binaryName := "fleeting-plugin-dummy"
	if runtime.GOOS == "windows" {
		binaryName += ".exe"
	}
	binaryName = filepath.Join(dir, binaryName)

	target, _ := filepath.Abs("plugin/fleeting-plugin-dummy/cmd/fleeting-plugin-dummy")

	cmd := exec.Command("go", "build", "-o", binaryName, target)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	err := cmd.Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	buf := new(bytes.Buffer)
	defer func() {
		require.Contains(t, buf.String(), "dummy shutdown called")
	}()

	logger := hclog.New(&hclog.LoggerOptions{Output: buf})
	runner, err := RunPlugin(binaryName, []byte(`{"MaxBuild": 1}`), WithPluginLogger(logger))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer runner.Kill()

	provisioner, err := Init(
		ctx,
		logger,
		runner.InstanceGroup(),
		WithUpdateInterval(time.Nanosecond),
		WithUpdateIntervalWhenExpecting(time.Nanosecond),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer provisioner.Shutdown(ctx)

	provisioner.Request(1)
	waitForProvisionerLen(t, provisioner, 1)
	inst := provisioner.Instances()[0]

	_, err = inst.ConnectInfo(ctx)
	if err != nil {
		t.Fatal(err)
	}
}

func waitForProvisionerLen(t *testing.T, provisioner *Provisioner, n int) {
	t.Helper()
	require.Eventually(t, func() bool {
		return len(provisioner.Instances()) == n
	}, 10*time.Second, 10*time.Millisecond,
		"expected %d instances, got %d", n, len(provisioner.Instances()))
}

func TestOptimalWait(t *testing.T) {
	const (
		noWait    = 0
		shortWait = 20 * time.Millisecond
		midWait   = 60 * time.Millisecond
		longWait  = 180 * time.Millisecond
	)

	type instanceUpdate struct {
		state    provider.State
		removing bool
	}

	tests := []struct {
		name                        string
		from                        instanceUpdate
		to                          instanceUpdate
		hasPending                  bool
		hasRequests                 bool
		transitionDuration          time.Duration
		updateInterval              time.Duration
		updateIntervalWhenExpecting time.Duration
		assertDuration              time.Duration
	}{
		{
			name:               "no instance state changes expected",
			from:               instanceUpdate{state: provider.StateRunning},
			transitionDuration: noWait,
			to:                 instanceUpdate{state: provider.StateRunning},
			assertDuration:     longWait,
		},
		{
			name:               "instance pending creation",
			from:               instanceUpdate{state: provider.StateCreating},
			transitionDuration: noWait,
			to:                 instanceUpdate{state: provider.StateCreating},
			assertDuration:     shortWait,
		},
		{
			name:               "no instance state changes expected -> instance creating",
			from:               instanceUpdate{state: provider.StateRunning},
			transitionDuration: midWait,
			to:                 instanceUpdate{state: provider.StateCreating},
			assertDuration:     midWait,
		},
		{
			name:               "no instance state changes expected -> instance deleting",
			from:               instanceUpdate{state: provider.StateRunning},
			transitionDuration: midWait,
			to:                 instanceUpdate{state: provider.StateDeleting},
			assertDuration:     midWait,
		},
		{
			name:               "no instance state changes expected -> instance removal requested",
			from:               instanceUpdate{state: provider.StateRunning},
			transitionDuration: midWait,
			to:                 instanceUpdate{state: provider.StateRunning, removing: true},
			assertDuration:     midWait,
		},
		{
			name:               "suspended instance uses slow poll",
			from:               instanceUpdate{state: provider.StateSuspended},
			transitionDuration: noWait,
			to:                 instanceUpdate{state: provider.StateSuspended},
			assertDuration:     longWait,
		},
		{
			name:               "no existing instance state changes, but is instance pending",
			from:               instanceUpdate{state: provider.StateRunning},
			transitionDuration: noWait,
			to:                 instanceUpdate{state: provider.StateRunning},
			hasPending:         true,
			assertDuration:     noWait,
		},
		{
			name:               "no instance state changes expected -> instance pending",
			from:               instanceUpdate{state: provider.StateRunning},
			transitionDuration: midWait,
			to:                 instanceUpdate{state: provider.StateRunning},
			hasPending:         true,
			assertDuration:     midWait,
		},
		{
			name:               "no instance state changes expected -> instance requested",
			from:               instanceUpdate{state: provider.StateRunning},
			transitionDuration: midWait,
			to:                 instanceUpdate{state: provider.StateRunning},
			hasRequests:        true,
			assertDuration:     midWait,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := Provisioner{
				opts: options{
					updateInterval:              longWait,
					updateIntervalWhenExpecting: shortWait,
				},
				instances: map[string]*instance{"instance": {id: "1", state: tc.from.state, removing: tc.from.removing}},
			}

			// transition instances 'from' -> 'to' after the transition delay,
			// this allows us to test for optimal timing changes (as we go from
			// not expecting to suddenly expecting an instance state change)
			done := make(chan struct{})
			defer func() { <-done }()
			go time.AfterFunc(tc.transitionDuration, func() {
				defer close(done)

				p.mu.Lock()
				defer p.mu.Unlock()

				inst := p.instances["instance"]
				inst.state = tc.to.state
				inst.removing = tc.to.removing
				p.instances["instance"] = inst

				if tc.hasPending {
					p.pending = append(p.pending, request{})
				}
				if tc.hasRequests {
					p.request = append(p.request, request{})
				}
			})

			if tc.transitionDuration == noWait {
				<-done
			}

			// sleep for the optimal amount of time
			start := time.Now()
			p.wait(start)

			// ensure we slept for that optimal time
			require.WithinDuration(t, start.Add(tc.assertDuration), start.Add(time.Since(start)), p.opts.updateIntervalWhenExpecting+p.opts.updateIntervalWhenExpecting/2)
		})
	}
}

func TestSuspendResumeWithoutCapability(t *testing.T) {
	ctx := t.Context()
	group := &dummy.InstanceGroup{MaxSize: 1}
	p, err := Init(ctx, nil, group)
	require.NoError(t, err)
	defer p.Shutdown(ctx)

	_, err = p.Suspend(ctx, []string{"any"})
	require.ErrorIs(t, err, provider.ErrSuspendResumeNotSupported)

	_, err = p.Resume(ctx, []string{"any"})
	require.ErrorIs(t, err, provider.ErrSuspendResumeNotSupported)

	err = p.ResumeAndWait(ctx, []string{"any"})
	require.ErrorIs(t, err, provider.ErrSuspendResumeNotSupported)
}

func TestSuspendResume(t *testing.T) {
	ctx := t.Context()

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	p, err := Init(ctx, nil, group,
		WithUpdateInterval(time.Nanosecond),
		WithUpdateIntervalWhenExpecting(time.Nanosecond),
	)
	require.NoError(t, err)
	defer p.Shutdown(ctx)

	// Request and wait for a running instance
	p.Request(1)
	waitForProvisionerLen(t, p, 1)
	instances := p.Instances()
	require.Len(t, instances, 1)

	require.True(t, instances[0].WaitForState(ctx, provider.StateRunning))
	require.Equal(t, provider.StateRunning, instances[0].State())

	// Suspend the instance
	succeeded, err := p.Suspend(ctx, []string{instances[0].ID()})
	require.NoError(t, err)
	require.Len(t, succeeded, 1)

	// Wait for reconciliation to pick up suspended state
	require.Eventually(t, func() bool {
		instances = p.Instances()
		return len(instances) == 1 && instances[0].State() == provider.StateSuspended
	}, time.Second, 10*time.Millisecond)

	// Verify capacity
	cap := p.Capacity()
	assert.Equal(t, 1, cap.Suspended)
	assert.Equal(t, 0, cap.Running)

	// Resume
	succeeded, err = p.Resume(ctx, []string{instances[0].ID()})
	require.NoError(t, err)
	require.Len(t, succeeded, 1)

	// Wait for running again
	require.Eventually(t, func() bool {
		instances = p.Instances()
		return len(instances) == 1 && instances[0].State() == provider.StateRunning
	}, time.Second, 10*time.Millisecond)

	// WaitForState should work after resume
	require.True(t, instances[0].WaitForState(ctx, provider.StateRunning))
}

func TestSuspendedInstanceNotReplaced(t *testing.T) {
	ctx := t.Context()

	group := &dummy.InstanceGroup{MaxSize: 2, Suspendable: true}
	p, err := Init(ctx, nil, group,
		WithUpdateInterval(time.Nanosecond),
		WithUpdateIntervalWhenExpecting(time.Nanosecond),
	)
	require.NoError(t, err)
	defer p.Shutdown(ctx)

	p.Request(1)
	waitForProvisionerLen(t, p, 1)
	instances := p.Instances()

	require.True(t, instances[0].WaitForState(ctx, provider.StateRunning))

	// Suspend
	_, err = p.Suspend(ctx, []string{instances[0].ID()})
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		return p.Instances()[0].State() == provider.StateSuspended
	}, time.Second, 10*time.Millisecond)

	// Verify no new instance is provisioned to replace the suspended one.
	require.Never(t, func() bool {
		return len(p.Instances()) > 1
	}, 500*time.Millisecond, 50*time.Millisecond, "suspended instance should not be replaced")
}

func TestSuspendResumeUnknownInstance(t *testing.T) {
	ctx := t.Context()
	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	p, err := Init(ctx, nil, group,
		WithUpdateInterval(time.Nanosecond),
		WithUpdateIntervalWhenExpecting(time.Nanosecond),
	)
	require.NoError(t, err)
	defer p.Shutdown(ctx)

	succeeded, err := p.Suspend(ctx, []string{"nonexistent-id"})
	require.NoError(t, err)
	assert.Empty(t, succeeded)

	succeeded, err = p.Resume(ctx, []string{"nonexistent-id"})
	require.NoError(t, err)
	assert.Empty(t, succeeded)

	err = p.ResumeAndWait(ctx, []string{"nonexistent-id"})
	require.NoError(t, err)
}

func TestDoubleSuspend(t *testing.T) {
	ctx := t.Context()

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	p, err := Init(ctx, nil, group,
		WithUpdateInterval(time.Nanosecond),
		WithUpdateIntervalWhenExpecting(time.Nanosecond),
	)
	require.NoError(t, err)
	defer p.Shutdown(ctx)

	p.Request(1)
	waitForProvisionerLen(t, p, 1)
	inst := p.Instances()[0]

	require.True(t, inst.WaitForState(ctx, provider.StateRunning))

	// First suspend
	succeeded, err := p.Suspend(ctx, []string{inst.ID()})
	require.NoError(t, err)
	require.Len(t, succeeded, 1)

	require.Eventually(t, func() bool {
		return inst.State() == provider.StateSuspended
	}, time.Second, 10*time.Millisecond)

	// Second suspend -- should not error. The exact succeeded list is
	// plugin-dependent; the important contract is that the instance
	// remains suspended and no error is returned.
	_, err = p.Suspend(ctx, []string{inst.ID()})
	require.NoError(t, err)
	assert.Equal(t, provider.StateSuspended, inst.State(), "instance should still be suspended after double suspend")
}

func TestSuspendedInstanceDeletedExternally(t *testing.T) {
	ctx := t.Context()

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	p, err := Init(ctx, nil, group,
		WithUpdateInterval(time.Nanosecond),
		WithUpdateIntervalWhenExpecting(time.Nanosecond),
	)
	require.NoError(t, err)
	defer p.Shutdown(ctx)

	p.Request(1)
	waitForProvisionerLen(t, p, 1)
	inst := p.Instances()[0]

	require.True(t, inst.WaitForState(ctx, provider.StateRunning))

	// Suspend
	_, err = p.Suspend(ctx, []string{inst.ID()})
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		return inst.State() == provider.StateSuspended
	}, time.Second, 10*time.Millisecond)

	// Simulate external deletion by removing from the dummy plugin.
	// The instance should be pruned via the normal missed-update timeout,
	// since providers are expected to report suspended instances. A
	// disappearance indicates the instance is genuinely gone.
	group.RemoveInstance(inst.ID())

	require.Eventually(t, func() bool {
		return len(p.Instances()) == 0
	}, 5*time.Second, 50*time.Millisecond, "suspended instance should be pruned after missed updates")
}

func TestDeleteSuspendedInstance(t *testing.T) {
	ctx := t.Context()

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	p, err := Init(ctx, nil, group,
		WithUpdateInterval(time.Nanosecond),
		WithUpdateIntervalWhenExpecting(time.Nanosecond),
	)
	require.NoError(t, err)
	defer p.Shutdown(ctx)

	p.Request(1)
	waitForProvisionerLen(t, p, 1)
	instances := p.Instances()

	require.True(t, instances[0].WaitForState(ctx, provider.StateRunning))

	// Suspend
	_, err = p.Suspend(ctx, []string{instances[0].ID()})
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		return p.Instances()[0].State() == provider.StateSuspended
	}, time.Second, 10*time.Millisecond)

	// Delete directly without resuming first.
	// The provisioner should accept deletion of a suspended instance
	// and eventually remove it via the normal deletion flow.
	instances[0].Delete()

	require.Eventually(t, func() bool {
		return len(p.Instances()) == 0
	}, time.Second, 10*time.Millisecond)
}

// TestResumeAndWait exercises the full ResumeAndWait flow including the async
// gap: ResumeAndWait is called while the instance is still transitioning
// (StateSuspending). It waits for StateSuspended before issuing the resume.
func TestResumeAndWait(t *testing.T) {
	ctx := t.Context()

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true, AsyncTransitions: true}
	p, err := Init(ctx, nil, group,
		WithUpdateInterval(time.Nanosecond),
		WithUpdateIntervalWhenExpecting(time.Nanosecond),
	)
	require.NoError(t, err)
	defer p.Shutdown(ctx)

	// Request and wait for a running instance
	p.Request(1)
	waitForProvisionerLen(t, p, 1)
	instances := p.Instances()
	id := instances[0].ID()

	group.SetInstanceState(id, provider.StateRunning)
	require.True(t, instances[0].WaitForState(ctx, provider.StateRunning))

	// Suspend -- async puts it in StateSuspending
	_, err = p.Suspend(ctx, []string{id})
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		return p.Instances()[0].State() == provider.StateSuspending
	}, time.Second, 10*time.Millisecond)

	// Complete the suspend transition in a goroutine after a short delay
	time.AfterFunc(100*time.Millisecond, func() {
		group.CompleteTransition(id)
	})

	// Call ResumeAndWait -- it should detect StateSuspending, wait for suspend,
	// then issue resume (which goes to StateResuming), then wait for running.
	// Complete the resume transition after another delay.
	time.AfterFunc(300*time.Millisecond, func() {
		group.CompleteTransition(id)
	})

	err = p.ResumeAndWait(ctx, []string{id})
	require.NoError(t, err)
	assert.Equal(t, provider.StateRunning, p.Instances()[0].State())
}

func TestResumeAndWaitRejectsDeletedInstance(t *testing.T) {
	ctx := t.Context()

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true, AsyncTransitions: true}
	p, err := Init(ctx, nil, group,
		WithUpdateInterval(time.Nanosecond),
		WithUpdateIntervalWhenExpecting(time.Nanosecond),
	)
	require.NoError(t, err)
	defer p.Shutdown(ctx)

	p.Request(1)
	waitForProvisionerLen(t, p, 1)
	instances := p.Instances()
	id := instances[0].ID()

	group.SetInstanceState(id, provider.StateRunning)
	require.True(t, instances[0].WaitForState(ctx, provider.StateRunning))

	// Delete and wait for StateDeleting
	instances[0].Delete()
	require.Eventually(t, func() bool {
		return p.Instances()[0].State() == provider.StateDeleting
	}, time.Second, 10*time.Millisecond)

	err = p.ResumeAndWait(ctx, []string{id})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "is being deleted")
}

func TestResumeAndWaitContextCancelled(t *testing.T) {
	initCtx := t.Context()

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true, AsyncTransitions: true}
	p, err := Init(initCtx, nil, group,
		WithUpdateInterval(time.Nanosecond),
		WithUpdateIntervalWhenExpecting(time.Nanosecond),
	)
	require.NoError(t, err)
	defer p.Shutdown(initCtx)

	// Request and wait for a running instance
	p.Request(1)
	waitForProvisionerLen(t, p, 1)
	instances := p.Instances()
	id := instances[0].ID()

	group.SetInstanceState(id, provider.StateRunning)
	require.True(t, instances[0].WaitForState(initCtx, provider.StateRunning))

	// Suspend and complete the transition so instance reaches StateSuspended
	_, err = p.Suspend(initCtx, []string{id})
	require.NoError(t, err)
	group.CompleteTransition(id)
	require.Eventually(t, func() bool {
		return p.Instances()[0].State() == provider.StateSuspended
	}, time.Second, 10*time.Millisecond)

	// Use a context with a short timeout -- don't complete the resume transition
	// so ResumeAndWait will block on WaitForState until the context times out.
	ctx, cancel := context.WithTimeout(initCtx, 200*time.Millisecond)
	defer cancel()

	err = p.ResumeAndWait(ctx, []string{id})
	require.Error(t, err)
	assert.ErrorIs(t, err, context.DeadlineExceeded)

	// Clean up: complete the transition so shutdown is clean
	group.CompleteTransition(id)
}

func TestResumeAndWaitSuspendTimeout(t *testing.T) {
	initCtx := t.Context()

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	p, err := Init(initCtx, nil, group,
		WithUpdateInterval(time.Nanosecond),
		WithUpdateIntervalWhenExpecting(time.Nanosecond),
		WithResumeWaitForSuspendedTimeout(100*time.Millisecond),
	)
	require.NoError(t, err)
	defer p.Shutdown(initCtx)

	// Request and wait for a running instance
	p.Request(1)
	waitForProvisionerLen(t, p, 1)
	instances := p.Instances()

	require.True(t, instances[0].WaitForState(initCtx, provider.StateRunning))

	// Call ResumeAndWait on a running instance that was never suspended.
	// Should timeout rather than hang forever via WithResumeWaitForSuspendedTimeout
	// rather than context cancellation.
	err = p.ResumeAndWait(initCtx, []string{instances[0].ID()})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "did not reach suspended state within")
}

func TestWaitForStateWakesAllWaiters(t *testing.T) {
	ctx := t.Context()
	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	p, err := Init(ctx, nil, group,
		WithUpdateInterval(time.Nanosecond),
		WithUpdateIntervalWhenExpecting(time.Nanosecond),
	)
	require.NoError(t, err)
	defer p.Shutdown(ctx)

	// Request and wait for a running instance
	p.Request(1)
	waitForProvisionerLen(t, p, 1)
	inst := p.Instances()[0]

	require.True(t, inst.WaitForState(ctx, provider.StateRunning))

	// Suspend and wait for suspended state
	_, err = p.Suspend(ctx, []string{inst.ID()})
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		return p.Instances()[0].State() == provider.StateSuspended
	}, time.Second, 10*time.Millisecond)

	// Start 10 goroutines, each waiting for StateRunning
	const numWaiters = 10
	var wg sync.WaitGroup
	var successes atomic.Int32

	waitCtx, waitCancel := context.WithTimeout(ctx, 10*time.Second)
	defer waitCancel()

	for i := 0; i < numWaiters; i++ {
		wg.Go(func() {
			if inst.WaitForState(waitCtx, provider.StateRunning) {
				successes.Add(1)
			}
		})
	}

	group.SetInstanceState(inst.ID(), provider.StateRunning)

	wg.Wait()
	assert.Equal(t, int32(numWaiters), successes.Load(), "all waiters should have seen StateRunning")
}

func TestWaitForStateRapidTransitions(t *testing.T) {
	ctx := t.Context()
	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	p, err := Init(ctx, nil, group,
		WithUpdateInterval(time.Nanosecond),
		WithUpdateIntervalWhenExpecting(time.Nanosecond),
	)
	require.NoError(t, err)
	defer p.Shutdown(ctx)

	// Request and wait for a running instance
	p.Request(1)
	waitForProvisionerLen(t, p, 1)
	inst := p.Instances()[0]

	require.True(t, inst.WaitForState(ctx, provider.StateRunning))

	// Start a goroutine that waits for StateSuspended
	resultCh := make(chan bool, 1)
	waitCtx, waitCancel := context.WithTimeout(ctx, 10*time.Second)
	defer waitCancel()

	go func() {
		resultCh <- inst.WaitForState(waitCtx, provider.StateSuspended)
	}()

	// Rapidly cycle through states in a separate goroutine. The sleep between
	// transitions is genuine pacing: it gives the waiter goroutine scheduling
	// time to observe the transient StateSuspended window. Without it, all
	// transitions can complete in microseconds and the waiter never gets a
	// chance to run.
	go func() {
		states := []provider.State{
			provider.StateRunning,
			provider.StateSuspending,
			provider.StateSuspended,
			provider.StateResuming,
			provider.StateRunning,
		}
		for cycle := 0; cycle < 3; cycle++ {
			for _, s := range states {
				group.SetInstanceState(inst.ID(), s)
				time.Sleep(time.Millisecond)
			}
		}
	}()

	// The waiter should eventually catch StateSuspended.
	require.Eventually(t, func() bool {
		select {
		case got := <-resultCh:
			assert.True(t, got, "waiter should have caught StateSuspended during state cycling")
			return true
		default:
			return false
		}
	}, 5*time.Second, 10*time.Millisecond)
}

func TestWaitForStateShutdown(t *testing.T) {
	ctx := t.Context()
	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	p, err := Init(ctx, nil, group,
		WithUpdateInterval(time.Nanosecond),
		WithUpdateIntervalWhenExpecting(time.Nanosecond),
	)
	require.NoError(t, err)

	// Request and wait for a running instance
	p.Request(1)
	waitForProvisionerLen(t, p, 1)
	inst := p.Instances()[0]

	require.True(t, inst.WaitForState(ctx, provider.StateRunning))

	// Start a goroutine waiting for a state that won't be reached
	resultCh := make(chan bool, 1)
	go func() {
		resultCh <- inst.WaitForState(ctx, provider.StateSuspended)
	}()

	p.Shutdown(ctx)

	// The waiter should return false promptly
	select {
	case got := <-resultCh:
		assert.False(t, got, "WaitForState should return false on shutdown")
	case <-time.After(1 * time.Second):
		t.Fatal("WaitForState did not return within 1 second after shutdown")
	}
}

func TestWaitForStateContextCancel(t *testing.T) {
	ctx := t.Context()
	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	p, err := Init(ctx, nil, group,
		WithUpdateInterval(time.Nanosecond),
		WithUpdateIntervalWhenExpecting(time.Nanosecond),
	)
	require.NoError(t, err)
	defer p.Shutdown(ctx)

	// Request and wait for a running instance
	p.Request(1)
	waitForProvisionerLen(t, p, 1)
	inst := p.Instances()[0]

	require.True(t, inst.WaitForState(ctx, provider.StateRunning))

	// Start a goroutine waiting for a state that won't be reached
	ctx, cancel := context.WithCancel(context.Background())
	resultCh := make(chan bool, 1)
	go func() {
		resultCh <- inst.WaitForState(ctx, provider.StateSuspended)
	}()

	cancel()

	// The waiter should return false promptly
	select {
	case got := <-resultCh:
		assert.False(t, got, "WaitForState should return false on context cancel")
	case <-time.After(1 * time.Second):
		t.Fatal("WaitForState did not return within 1 second after context cancel")
	}
}

func TestWaitForStateDifferentTargets(t *testing.T) {
	ctx := t.Context()
	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}
	p, err := Init(ctx, nil, group,
		WithUpdateInterval(time.Nanosecond),
		WithUpdateIntervalWhenExpecting(time.Nanosecond),
	)
	require.NoError(t, err)
	defer p.Shutdown(ctx)

	// Request and wait for a running instance
	p.Request(1)
	waitForProvisionerLen(t, p, 1)
	inst := p.Instances()[0]

	require.True(t, inst.WaitForState(ctx, provider.StateRunning))

	// Suspend the instance
	_, err = p.Suspend(ctx, []string{inst.ID()})
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		return p.Instances()[0].State() == provider.StateSuspended
	}, time.Second, 10*time.Millisecond)

	waitCtx, waitCancel := context.WithTimeout(ctx, 10*time.Second)
	defer waitCancel()

	// Start two goroutines waiting for different target states
	channelA := make(chan bool, 1)
	channelB := make(chan bool, 1)

	go func() {
		channelA <- inst.WaitForState(waitCtx, provider.StateResuming)
	}()
	go func() {
		channelB <- inst.WaitForState(waitCtx, provider.StateRunning)
	}()

	// Transition to StateResuming -- goroutine A should return true, B should still wait
	group.SetInstanceState(inst.ID(), provider.StateResuming)

	select {
	case got := <-channelA:
		assert.True(t, got, "waiter A should see StateResuming")
	case <-time.After(5 * time.Second):
		t.Fatal("waiter A did not return after StateResuming transition")
	}

	// B should still be waiting
	select {
	case <-channelB:
		t.Fatal("waiter B returned early -- should still be waiting for StateRunning")
	case <-time.After(100 * time.Millisecond):
		// expected: B is still blocked
	}

	// Transition to StateRunning -- goroutine B should return true
	group.SetInstanceState(inst.ID(), provider.StateRunning)

	select {
	case got := <-channelB:
		assert.True(t, got, "waiter B should see StateRunning")
	case <-time.After(5 * time.Second):
		t.Fatal("waiter B did not return after StateRunning transition")
	}
}

func BenchmarkProvisioner(b *testing.B) {
	ctx := b.Context()
	b.ReportAllocs()

	subCh := make(chan Instance, 100)
	for n := 0; n < b.N; n++ {
		provisioner, err := Init(
			ctx,
			hclog.NewNullLogger(),
			&dummy.InstanceGroup{},
			WithUpdateInterval(time.Nanosecond),
			WithUpdateIntervalWhenExpecting(time.Nanosecond),
			WithShutdownDeletionRetries(0),
			WithSubscriber(func(instances []Instance) {
				for _, inst := range instances {
					subCh <- inst
				}
			}),
		)

		if err != nil {
			panic(err)
		}

		go func() {
			for i := 0; i < 10000; i++ {
				provisioner.Request(1)
			}
		}()

		for i := 0; i < 10000; i++ {
			inst := <-subCh
			inst.Delete()
		}

		provisioner.Shutdown(ctx)
	}
}

func TestInstanceSuspend(t *testing.T) {
	ctx := t.Context()

	group := &dummy.InstanceGroup{MaxSize: 1, Suspendable: true}

	p, err := Init(ctx, nil, group,
		WithUpdateInterval(time.Nanosecond),
		WithUpdateIntervalWhenExpecting(time.Nanosecond),
	)
	require.NoError(t, err)
	defer p.Shutdown(ctx)

	p.Request(1)
	waitForProvisionerLen(t, p, 1)

	inst := p.Instances()[0]
	instanceID := inst.ID()

	require.True(t, inst.WaitForState(ctx, provider.StateRunning))

	// Suspend marks the instance; the reconcile loop picks it up
	inst.Suspend()

	// The reconcile loop should suspend the instance
	require.Eventually(t, func() bool {
		for _, di := range group.List() {
			if di.ID == instanceID && di.State == provider.StateSuspended {
				return true
			}
		}
		return false
	}, 5*time.Second, 10*time.Millisecond, "instance should reach StateSuspended")
}

