package dummy

import (
	"crypto/rand"
	"encoding/hex"

	"gitlab.com/gitlab-org/fleeting/fleeting/provider"
)

func (g *InstanceGroup) init() {
	if g.instances == nil {
		g.instances = make(map[string]*Instance)

		if g.MaxSize == 0 {
			g.MaxSize = 10000
		}
	}
}

func (g *InstanceGroup) List() []Instance {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.init()

	var instances []Instance
	for _, inst := range g.instances {
		instances = append(instances, Instance{
			ID:    inst.ID,
			State: inst.State,
		})
	}

	return instances
}

func (g *InstanceGroup) AddInstance(state provider.State) string {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.init()

	var b [8]byte
	rand.Read(b[:])

	id := hex.EncodeToString(b[:])
	g.instances[id] = &Instance{
		ID:    id,
		State: state,
	}

	return id
}

func (g *InstanceGroup) RemoveInstance(id string) {
	g.mu.Lock()
	defer g.mu.Unlock()

	delete(g.instances, id)
}

func (g *InstanceGroup) SetInstanceState(id string, state provider.State) {
	g.mu.Lock()
	defer g.mu.Unlock()

	inst, ok := g.instances[id]
	if !ok {
		return
	}

	inst.State = state
}

func (g *InstanceGroup) registerTransition(id string, targetState provider.State) {
	g.pendingMu.Lock()
	defer g.pendingMu.Unlock()
	if g.pending == nil {
		g.pending = make(map[string]provider.State)
	}
	g.pending[id] = targetState
}

// autoCompleteTransitions applies all registered transitions immediately.
// Called by Update() when AsyncTransitions is false.
func (g *InstanceGroup) autoCompleteTransitions() {
	g.pendingMu.Lock()
	snapshot := g.pending
	g.pending = nil
	g.pendingMu.Unlock()

	g.mu.Lock()
	defer g.mu.Unlock()
	for id, targetState := range snapshot {
		if inst, ok := g.instances[id]; ok {
			inst.State = targetState
		}
	}
}

// CompleteTransition advances an instance from its intermediate state
// to the registered target state. Used in tests with AsyncTransitions
// to simulate async cloud provider transitions.
func (g *InstanceGroup) CompleteTransition(id string) {
	g.pendingMu.Lock()
	targetState, ok := g.pending[id]
	if !ok {
		g.pendingMu.Unlock()
		return
	}
	delete(g.pending, id)
	g.pendingMu.Unlock()

	g.mu.Lock()
	defer g.mu.Unlock()
	if inst, ok := g.instances[id]; ok {
		inst.State = targetState
	}
}
