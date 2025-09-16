package network

import (
	"sync/atomic"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

type faultTolerantClientJobTrace struct {
	trace clientJobTrace

	manager common.JobManager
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
