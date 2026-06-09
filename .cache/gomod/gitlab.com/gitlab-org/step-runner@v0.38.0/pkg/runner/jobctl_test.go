package runner_test

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
)

func TestJobCtrl_RequestCancel(t *testing.T) {
	t.Run("closes the cancelled channel", func(t *testing.T) {
		j := runner.NewJobCtrl(0)

		j.RequestCancel()

		select {
		case <-j.Cancelled():
			// channel closed as expected
		case <-t.Context().Done():
			require.Fail(t, "timed out waiting for cancel channel to close")
		}
	})

	t.Run("is idempotent", func(t *testing.T) {
		j := runner.NewJobCtrl(0)

		require.NotPanics(t, func() {
			j.RequestCancel()
			j.RequestCancel()
			j.RequestCancel()
		})
	})

	t.Run("is safe to call concurrently", func(t *testing.T) {
		j := runner.NewJobCtrl(0)

		var wg sync.WaitGroup
		for range 10 {
			wg.Go(func() {
				j.RequestCancel()
			})
		}

		wg.Wait()
	})
}

func TestJobCtrl_Cancelled(t *testing.T) {
	t.Run("returns non-nil channel for initialised JobCtrl", func(t *testing.T) {
		j := runner.NewJobCtrl(5 * time.Second)
		assert.NotNil(t, j.Cancelled())
		assert.Equal(t, 5*time.Second, j.GracefulExitDelay)
	})

	t.Run("channel is open before RequestCancel is called", func(t *testing.T) {
		j := runner.NewJobCtrl(0)

		select {
		case <-j.Cancelled():
			require.Fail(t, "cancel channel should be open before RequestCancel is called")
		default:
		}
	})
}
