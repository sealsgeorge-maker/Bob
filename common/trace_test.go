package common

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTraceSuspendReturnsError documents that the stub *Trace used by buildtest
// helpers and `gitlab-runner exec` does not actually persist environment keys.
// Returning an error here ensures the autoscaler provider's Suspend path
// (executors/internal/autoscaler/provider.go) takes the safe Release branch
// instead of leaking the instance behind a slot it cannot resume.
func TestTraceSuspendReturnsError(t *testing.T) {
	tr := &Trace{}
	err := tr.Suspend("any-key")
	require.Error(t, err)
	assert.Contains(t, strings.ToLower(err.Error()), "not supported")
}
