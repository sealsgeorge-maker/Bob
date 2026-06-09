package dummy

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/hashicorp/go-hclog"

	"gitlab.com/gitlab-org/fleeting/fleeting/provider"
)

var _ provider.InstanceGroup = (*InstanceGroup)(nil)

type InstanceGroup struct {
	MaxSize     int
	ListenSSH   bool
	Suspendable bool
	// AsyncTransitions disables auto-advance of intermediate states.
	// When false (default), Update() automatically advances intermediate
	// states (e.g. StateDeleting -> StateDeleted). When true, states stay
	// in their intermediate form until SetInstanceState() or
	// CompleteTransition() is called.
	AsyncTransitions bool

	mu        sync.Mutex
	instances map[string]*Instance
	settings  provider.Settings

	logger hclog.Logger

	sshAddr     string
	sshShutdown func()

	pendingMu sync.Mutex
	pending   map[string]provider.State // registered state advances

	// calls tracks the number of times each provider.InstanceGroup method
	// has been invoked on this dummy. Keyed by the exact Go method name
	// (e.g. "Resume"). Values are *atomic.Int64. Read via CallCount.
	calls sync.Map
}

// recordCall increments the call counter for the given method name. Used
// internally by the provider.InstanceGroup method implementations so tests
// can assert on invocation counts via CallCount.
func (g *InstanceGroup) recordCall(method string) {
	c, ok := g.calls.Load(method)
	if !ok {
		c, _ = g.calls.LoadOrStore(method, new(atomic.Int64))
	}
	c.(*atomic.Int64).Add(1)
}

// CallCount returns the number of times the named provider.InstanceGroup
// method has been invoked on this dummy. Returns 0 for unknown method
// names. Safe for concurrent use.
func (g *InstanceGroup) CallCount(method string) int64 {
	c, ok := g.calls.Load(method)
	if !ok {
		return 0
	}
	return c.(*atomic.Int64).Load()
}

type Instance struct {
	ID    string
	State provider.State
}

func (g *InstanceGroup) Init(_ context.Context, logger hclog.Logger, settings provider.Settings) (provider.ProviderInfo, error) {
	g.recordCall("Init")
	g.logger = logger

	g.init()
	g.settings = settings

	if g.ListenSSH {
		shutdown, addr, err := sshServe(logger)
		if err != nil {
			return provider.ProviderInfo{}, err
		}
		g.sshAddr = addr
		g.sshShutdown = shutdown
	}

	info := provider.ProviderInfo{
		ID:      "dummy/dummy",
		MaxSize: g.MaxSize,
		Version: "dummy version",
	}

	if g.Suspendable {
		info.Capabilities = []provider.Capability{provider.CapabilitySuspendResume}
	}

	return info, nil
}

func (g *InstanceGroup) Update(_ context.Context, update func(id string, state provider.State)) error {
	g.recordCall("Update")
	if !g.AsyncTransitions {
		g.autoCompleteTransitions()
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	for _, inst := range g.instances {
		update(inst.ID, inst.State)
	}

	return nil
}

func (g *InstanceGroup) Increase(_ context.Context, delta int) (int, error) {
	g.recordCall("Increase")
	for i := 0; i < delta; i++ {
		id := g.AddInstance(provider.StateCreating)
		g.registerTransition(id, provider.StateRunning)
	}

	return delta, nil
}

func (g *InstanceGroup) Decrease(_ context.Context, instances []string) ([]string, error) {
	g.recordCall("Decrease")
	g.mu.Lock()
	defer g.mu.Unlock()

	success := make([]string, 0, len(instances))

	for _, id := range instances {
		inst, ok := g.instances[id]
		if !ok {
			return success, fmt.Errorf("instance (%q) not found", id)
		}

		inst.State = provider.StateDeleting
		g.registerTransition(id, provider.StateDeleted)
		success = append(success, id)
	}

	return success, nil
}

func (g *InstanceGroup) ConnectInfo(ctx context.Context, instance string) (provider.ConnectInfo, error) {
	g.recordCall("ConnectInfo")
	g.mu.Lock()
	defer g.mu.Unlock()

	_, ok := g.instances[instance]
	if !ok {
		return provider.ConnectInfo{}, fmt.Errorf("instance %s does not exist", instance)
	}

	return provider.ConnectInfo{
		ConnectorConfig: g.settings.ConnectorConfig,
		ExternalAddr:    g.sshAddr,
		InternalAddr:    g.sshAddr,
	}, nil
}

func (g *InstanceGroup) Heartbeat(_ context.Context, instance string) error {
	g.recordCall("Heartbeat")
	g.mu.Lock()
	defer g.mu.Unlock()

	_, ok := g.instances[instance]
	if !ok {
		return fmt.Errorf("instance %s does not exist", instance)
	}

	return nil
}

func (g *InstanceGroup) Suspend(ctx context.Context, instances []string) ([]string, error) {
	g.recordCall("Suspend")
	g.mu.Lock()
	defer g.mu.Unlock()
	var succeeded []string
	for _, id := range instances {
		inst, ok := g.instances[id]
		if !ok {
			continue
		}
		inst.State = provider.StateSuspending
		g.registerTransition(id, provider.StateSuspended)
		succeeded = append(succeeded, id)
	}
	return succeeded, nil
}

func (g *InstanceGroup) Resume(ctx context.Context, instances []string) ([]string, error) {
	g.recordCall("Resume")
	g.mu.Lock()
	defer g.mu.Unlock()
	var succeeded []string
	for _, id := range instances {
		inst, ok := g.instances[id]
		if !ok {
			continue
		}
		inst.State = provider.StateResuming
		g.registerTransition(id, provider.StateRunning)
		succeeded = append(succeeded, id)
	}
	return succeeded, nil
}

func (g *InstanceGroup) Shutdown(ctx context.Context) error {
	g.recordCall("Shutdown")
	if g.sshShutdown != nil {
		g.sshShutdown()
	}

	g.logger.Info("dummy shutdown called")
	return nil
}
