package commands

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// observedMaxBuildID is a real max(p_ci_builds.id) sample (~1.5e10). Synthetic
// canary IDs must sit far above this and stay positive.
const observedMaxBuildID int64 = 15_080_631_350

func TestNextBootVerifyJobID(t *testing.T) {
	bootVerifyJobSeq.Store(0)

	const n = 4096
	require.Less(t, int64(n), bootVerifyIDCounterMask, "test assumes no counter wrap within n")

	seen := make(map[int64]struct{}, n)
	for range n {
		id := nextBootVerifyJobID()

		assert.Positive(t, id, "synthetic ID must stay positive")
		assert.Greater(t, id, observedMaxBuildID, "synthetic ID must sit far above real build IDs")
		assert.GreaterOrEqual(t, id, bootVerifyIDBase, "synthetic ID must fall in the reserved high region")

		_, dup := seen[id]
		assert.Falsef(t, dup, "synthetic ID %d repeated within the counter range", id)
		seen[id] = struct{}{}
	}
}

func TestNextBootVerifyJobIDWrapsWithinRegion(t *testing.T) {
	// Park the counter at its max so the next Add wraps the low bits to zero.
	bootVerifyJobSeq.Store(bootVerifyIDCounterMask)

	id := nextBootVerifyJobID()

	assert.Positive(t, id)
	assert.Equal(t, bootVerifyIDBase, id, "wrap must land back on the region base, not escape it")
	assert.Equal(t, bootVerifyIDBase, id&^bootVerifyIDCounterMask, "high marker bits must be preserved across a wrap")
}
