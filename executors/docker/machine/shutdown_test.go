//go:build !integration

package machine

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/docker"
)

func TestMachineProvider_Shutdown_NoDrainConfig(t *testing.T) {
	p := newMachineProvider()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	p.Shutdown(ctx)
}

func TestMachineProvider_Shutdown_DrainDisabled(t *testing.T) {
	p := newMachineProvider()

	p.drainConfigs["test-token"] = &common.DockerMachineShutdownDrain{
		Enabled:      false,
		Concurrency:  3,
		MaxRetries:   3,
		RetryBackoff: 5 * time.Second,
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	p.Shutdown(ctx)
}

func TestMachineProvider_Shutdown_NoIdleMachines(t *testing.T) {
	p := newMachineProvider()

	p.drainConfigs["test-token"] = &common.DockerMachineShutdownDrain{
		Enabled:      true,
		Concurrency:  3,
		MaxRetries:   3,
		RetryBackoff: 100 * time.Millisecond,
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	p.Shutdown(ctx)
}

func TestMachineProvider_Shutdown_DrainsIdleMachines(t *testing.T) {
	machine := new(docker.MockMachine)

	p := newMachineProvider()
	p.machine = machine

	p.drainConfigs["test-token"] = &common.DockerMachineShutdownDrain{
		Enabled:      true,
		Concurrency:  3,
		MaxRetries:   3,
		RetryBackoff: 100 * time.Millisecond,
	}

	for i := 0; i < 5; i++ {
		name := fmt.Sprintf("test-machine-%d", i)
		p.details[name] = &machineDetails{
			Name:    name,
			State:   machineStateIdle,
			Created: time.Now(),
		}
	}

	machine.On("Exist", mock.Anything, mock.Anything).Return(true)
	machine.On("Stop", mock.Anything, mock.Anything).Return(nil)
	machine.On("Remove", mock.Anything, mock.Anything).Return(nil)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	p.Shutdown(ctx)

	assert.Empty(t, p.details)
	machine.AssertNumberOfCalls(t, "Remove", 5)
}

func TestMachineProvider_Shutdown_ConcurrencyLimit(t *testing.T) {
	machine := new(docker.MockMachine)

	p := newMachineProvider()
	p.machine = machine

	concurrency := 2

	p.drainConfigs["test-token"] = &common.DockerMachineShutdownDrain{
		Enabled:      true,
		Concurrency:  concurrency,
		MaxRetries:   1,
		RetryBackoff: 10 * time.Millisecond,
	}

	numMachines := 10
	for i := 0; i < numMachines; i++ {
		name := fmt.Sprintf("test-machine-%d", i)
		p.details[name] = &machineDetails{
			Name:    name,
			State:   machineStateIdle,
			Created: time.Now(),
		}
	}

	var maxConcurrent int32
	var currentConcurrent int32

	machine.On("Exist", mock.Anything, mock.Anything).Return(true)
	machine.On("Stop", mock.Anything, mock.Anything).Return(nil)
	machine.On("Remove", mock.Anything, mock.Anything).Run(func(args mock.Arguments) {
		current := atomic.AddInt32(&currentConcurrent, 1)
		for {
			old := atomic.LoadInt32(&maxConcurrent)
			if current <= old || atomic.CompareAndSwapInt32(&maxConcurrent, old, current) {
				break
			}
		}

		time.Sleep(100 * time.Millisecond)

		atomic.AddInt32(&currentConcurrent, -1)
	}).Return(nil)

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	p.Shutdown(ctx)

	assert.LessOrEqual(t, atomic.LoadInt32(&maxConcurrent), int32(concurrency))
	machine.AssertNumberOfCalls(t, "Remove", numMachines)
}

func TestMachineProvider_Shutdown_RetryOnFailure(t *testing.T) {
	machine := new(docker.MockMachine)

	p := newMachineProvider()
	p.machine = machine

	p.drainConfigs["test-token"] = &common.DockerMachineShutdownDrain{
		Enabled:      true,
		Concurrency:  1,
		MaxRetries:   3,
		RetryBackoff: 10 * time.Millisecond,
	}

	p.details["test-machine"] = &machineDetails{
		Name:    "test-machine",
		State:   machineStateIdle,
		Created: time.Now(),
	}

	var callCount int32
	machine.On("Exist", mock.Anything, mock.Anything).Return(true)
	machine.On("Stop", mock.Anything, mock.Anything).Return(nil)
	machine.On("Remove", mock.Anything, mock.Anything).Run(func(args mock.Arguments) {
		atomic.AddInt32(&callCount, 1)
	}).Return(func(ctx context.Context, name string) error {
		if atomic.LoadInt32(&callCount) < 3 {
			return errors.New("simulated failure")
		}
		return nil
	})

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	p.Shutdown(ctx)

	// Initial attempt + up to 3 retries = max 4 calls
	assert.GreaterOrEqual(t, atomic.LoadInt32(&callCount), int32(3))
}

func TestMachineProvider_Shutdown_Timeout(t *testing.T) {
	machine := new(docker.MockMachine)

	p := newMachineProvider()
	p.machine = machine

	p.drainConfigs["test-token"] = &common.DockerMachineShutdownDrain{
		Enabled:      true,
		Concurrency:  1,
		MaxRetries:   3,
		RetryBackoff: 10 * time.Millisecond,
		Timeout:      100 * time.Millisecond,
	}

	for i := 0; i < 10; i++ {
		name := fmt.Sprintf("test-machine-%d", i)
		p.details[name] = &machineDetails{
			Name:    name,
			State:   machineStateIdle,
			Created: time.Now(),
		}
	}

	machine.On("Exist", mock.Anything, mock.Anything).Return(true)
	machine.On("Stop", mock.Anything, mock.Anything).Return(nil)
	machine.On("Remove", mock.Anything, mock.Anything).Run(func(args mock.Arguments) {
		time.Sleep(50 * time.Millisecond)
	}).Return(nil)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	start := time.Now()
	p.Shutdown(ctx)
	elapsed := time.Since(start)

	assert.Less(t, elapsed, 2*time.Second)
}

func TestMachineProvider_Shutdown_SkipsNonIdleMachines(t *testing.T) {
	machine := new(docker.MockMachine)

	p := newMachineProvider()
	p.machine = machine

	p.drainConfigs["test-token"] = &common.DockerMachineShutdownDrain{
		Enabled:      true,
		Concurrency:  3,
		MaxRetries:   3,
		RetryBackoff: 10 * time.Millisecond,
	}

	p.details["idle-machine"] = &machineDetails{
		Name:    "idle-machine",
		State:   machineStateIdle,
		Created: time.Now(),
	}
	p.details["used-machine"] = &machineDetails{
		Name:    "used-machine",
		State:   machineStateUsed,
		Created: time.Now(),
	}
	p.details["creating-machine"] = &machineDetails{
		Name:    "creating-machine",
		State:   machineStateCreating,
		Created: time.Now(),
	}

	machine.On("Exist", mock.Anything, mock.Anything).Return(true)
	machine.On("Stop", mock.Anything, mock.Anything).Return(nil)
	machine.On("Remove", mock.Anything, mock.Anything).Return(nil)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	p.Shutdown(ctx)

	machine.AssertNumberOfCalls(t, "Remove", 1)
	assert.Len(t, p.details, 2)
}

func TestMachineProvider_MergeDrainConfigs(t *testing.T) {
	p := newMachineProvider()

	configs := []*common.DockerMachineShutdownDrain{
		{
			Enabled:      false,
			Concurrency:  2,
			MaxRetries:   1,
			RetryBackoff: 1 * time.Second,
			Timeout:      30 * time.Second,
		},
		{
			Enabled:      true,
			Concurrency:  5,
			MaxRetries:   3,
			RetryBackoff: 5 * time.Second,
			Timeout:      60 * time.Second,
		},
		{
			Enabled:      true,
			Concurrency:  3,
			MaxRetries:   2,
			RetryBackoff: 10 * time.Second,
			Timeout:      45 * time.Second,
		},
	}

	result := p.mergeDrainConfigs(configs)

	assert.True(t, result.Enabled)
	assert.Equal(t, 5, result.Concurrency)
	assert.Equal(t, 3, result.MaxRetries)
	assert.Equal(t, 10*time.Second, result.RetryBackoff)
	assert.Equal(t, 60*time.Second, result.Timeout)
}

func TestMachineProvider_CollectIdleMachines(t *testing.T) {
	p := newMachineProvider()

	states := []struct {
		name  string
		state machineState
	}{
		{"idle-1", machineStateIdle},
		{"idle-2", machineStateIdle},
		{"used", machineStateUsed},
		{"creating", machineStateCreating},
		{"acquired", machineStateAcquired},
		{"removing", machineStateRemoving},
	}

	for _, s := range states {
		p.details[s.name] = &machineDetails{
			Name:  s.name,
			State: s.state,
		}
	}

	idle := p.collectIdleMachines()

	assert.Len(t, idle, 2)
	for _, m := range idle {
		assert.Equal(t, machineStateIdle, m.State)
	}
}

func TestDockerMachineShutdownDrain_GetConcurrency(t *testing.T) {
	tests := []struct {
		name     string
		config   *common.DockerMachineShutdownDrain
		expected int
	}{
		{
			name:     "nil config",
			config:   nil,
			expected: common.DefaultShutdownDrainConcurrency,
		},
		{
			name:     "zero uses default",
			config:   &common.DockerMachineShutdownDrain{Concurrency: 0},
			expected: common.DefaultShutdownDrainConcurrency,
		},
		{
			name:     "custom value",
			config:   &common.DockerMachineShutdownDrain{Concurrency: 10},
			expected: 10,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, tt.config.GetConcurrency())
		})
	}
}

func TestDockerMachineShutdownDrain_GetMaxRetries(t *testing.T) {
	tests := []struct {
		name     string
		config   *common.DockerMachineShutdownDrain
		expected int
	}{
		{
			name:     "nil config",
			config:   nil,
			expected: common.DefaultShutdownDrainMaxRetries,
		},
		{
			name:     "custom value",
			config:   &common.DockerMachineShutdownDrain{MaxRetries: 5},
			expected: 5,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, tt.config.GetMaxRetries())
		})
	}
}

func TestDockerMachineShutdownDrain_GetRetryBackoff(t *testing.T) {
	tests := []struct {
		name     string
		config   *common.DockerMachineShutdownDrain
		expected time.Duration
	}{
		{
			name:     "nil config",
			config:   nil,
			expected: common.DefaultShutdownDrainRetryBackoff,
		},
		{
			name:     "custom value",
			config:   &common.DockerMachineShutdownDrain{RetryBackoff: 10 * time.Second},
			expected: 10 * time.Second,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, tt.config.GetRetryBackoff())
		})
	}
}

func TestDockerMachineShutdownDrain_IsEnabled(t *testing.T) {
	tests := []struct {
		name     string
		config   *common.DockerMachineShutdownDrain
		expected bool
	}{
		{
			name:     "nil config",
			config:   nil,
			expected: false,
		},
		{
			name:     "disabled",
			config:   &common.DockerMachineShutdownDrain{Enabled: false},
			expected: false,
		},
		{
			name:     "enabled",
			config:   &common.DockerMachineShutdownDrain{Enabled: true},
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, tt.config.IsEnabled())
		})
	}
}
