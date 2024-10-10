//go:build !integration

package helpers_test

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/gitlab-org/gitlab-runner/helpers"
)

func TestBroadcaster(t *testing.T) {
	const (
		nrOfSubscribers = 42
	)

	b := helpers.Broadcaster[string]{}
	wg := &sync.WaitGroup{}
	res := make(chan string, nrOfSubscribers)

	for range nrOfSubscribers {
		ch := b.Subscribe()
		wg.Add(1)
		go func(ch <-chan string) {
			wg.Done()
			data := <-ch
			res <- data
		}(ch)
	}
	wg.Wait()

	err := b.Broadcast("some-data")
	require.NoError(t, err)

	for range nrOfSubscribers {
		assert.Equal(t, "some-data", <-res)
	}
}

func TestBroadcasterNoSubscribers(t *testing.T) {
	b := &helpers.Broadcaster[string]{}
	err := b.Broadcast("something")
	assert.NoError(t, err)
}

func TestBroadcasterBuffered(t *testing.T) {
	const (
		nrOfSubscribers = 42
	)

	b := helpers.Broadcaster[string]{}

	// register subscribers with buffer of size 1, but never read/listen on them
	for range nrOfSubscribers {
		b.SubscribeBuffered(1)
	}

	err := b.Broadcast("some-data")
	require.NoError(t, err)

	err = b.Broadcast("some-other-data")
	if assert.Error(t, err, "buffer is full & broadcast should error") {
		assert.Len(t, strings.Split(err.Error(), "\n"), nrOfSubscribers, "expected %d errors", nrOfSubscribers)
	}
}

func TestBroadcasterClose(t *testing.T) {
	b := helpers.Broadcaster[string]{}
	sub := b.SubscribeBuffered(1)

	err := b.BroadcastAndClose("some-data")
	require.NoError(t, err)

	assert.Equal(t, "some-data", <-sub)

	_, ok := <-sub
	assert.False(t, ok, "expected channel to be closed")

	assert.PanicsWithError(t, "send on closed channel", func() {
		_ = b.Broadcast("some-other-data")
	})
}

func TestBroadcasterSendTimeout(t *testing.T) {
	tests := []struct {
		sendTimeout       time.Duration
		waitBeforeReceive time.Duration
		expectErr         bool
	}{
		{
			sendTimeout:       time.Millisecond,
			waitBeforeReceive: time.Microsecond,
			expectErr:         false,
		},
		{
			sendTimeout:       time.Microsecond,
			waitBeforeReceive: time.Millisecond,
			expectErr:         true,
		},
	}

	for _, test := range tests {
		t.Run("", func(t *testing.T) {
			b := helpers.Broadcaster[string]{
				SendTimeout: &test.sendTimeout,
			}

			sub := b.Subscribe()
			done := make(chan struct{})

			time.AfterFunc(test.waitBeforeReceive, func() {
				assert.Equal(t, "some-data", <-sub)
				close(done)
			})

			err := b.Broadcast("some-data")
			if test.expectErr {
				assert.ErrorContains(t, err, "not ready to receive")
			} else {
				assert.NoError(t, err)

				// If we expect the broadcast to succeed, the receiver should receive a message and we want to wait for the
				// assertion on its content.
				<-done
			}
		})
	}
}
