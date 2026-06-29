package commands

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// observedMaxBuildID is a real max(p_ci_builds.id) sample.
const observedMaxBuildID int64 = 15_080_631_350

func TestNextBootVerifyJobID(t *testing.T) {
	bootVerifyJobSeq.Store(0)

	const n = 4096
	require.Less(t, int64(n), bootVerifyIDCounterMask, "n must stay under the counter range")

	seen := make(map[int64]struct{}, n)
	for range n {
		id := nextBootVerifyJobID()

		assert.Positive(t, id)
		assert.Greater(t, id, observedMaxBuildID)
		assert.GreaterOrEqual(t, id, bootVerifyIDBase)

		_, dup := seen[id]
		assert.Falsef(t, dup, "repeated id %d", id)
		seen[id] = struct{}{}
	}
}

func TestNextBootVerifyJobIDWrapsWithinRegion(t *testing.T) {
	// Park the counter at its max so the next Add wraps the low bits to zero.
	bootVerifyJobSeq.Store(bootVerifyIDCounterMask)

	id := nextBootVerifyJobID()

	assert.Positive(t, id)
	assert.Equal(t, bootVerifyIDBase, id)
	assert.Equal(t, bootVerifyIDBase, id&^bootVerifyIDCounterMask)
}
