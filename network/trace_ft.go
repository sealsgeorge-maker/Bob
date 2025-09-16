package network

import (
	"sync/atomic"
)

type faultTolerantClientJobTrace struct {
	trace clientJobTrace

	enabled atomic.Bool
}

func (c *faultTolerantClientJobTrace) Write(data []byte) (int, error) {
	if !c.enabled.Load() {
		return 0, nil
	}

	return c.trace.Write(data)
}

func (c *faultTolerantClientJobTrace) Disable() {
	c.enabled.Store(false)
}

func (c *faultTolerantClientJobTrace) Enable() {
	c.enabled.Store(true)
}
