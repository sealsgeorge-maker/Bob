//go:build !integration

package broadcast_test

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/broadcast"
)

func TestBroadcaster(t *testing.T) {
	const (
		nrOfSubscribers = 42
	)

	b := broadcast.Broadcaster[string]{}
	res := make(chan string, nrOfSubscribers)

	for range nrOfSubscribers {
		sub := b.Subscribe()
		defer sub.Stop()
		go func() {
			res <- <-sub.Events()
		}()
	}

	err := b.Broadcast("some-data")
	require.NoError(t, err)

	for range nrOfSubscribers {
		assert.Equal(t, "some-data", <-res)
	}
}

func TestBroadcasterNoSubscribers(t *testing.T) {
	b := &broadcast.Broadcaster[string]{}
	err := b.Broadcast("something")
	assert.NoError(t, err)
}

func TestBroadcasterUnsubscribe(t *testing.T) {
	b := &broadcast.Broadcaster[string]{}
	sub := b.Subscribe()

	events := make(chan string, 10)

	go func() {
		events <- <-sub.Events()
	}()

	err := b.Broadcast("should receive")
	assert.NoError(t, err)

	sub.Stop()

	err = b.Broadcast("should NOT receive")
	assert.NoError(t, err)

	assert.Equal(t, []string{"should receive"}, collectAll(events))
}

func TestBroadcasterSubscribeUnsubscribeConcurrent(t *testing.T) {
	const nrOfSubscribers = 112

	b := &broadcast.Broadcaster[string]{
		SendTimeout: ptr(time.Duration(0)),
	}

	subscribers := make(chan *broadcast.Subscription[string], nrOfSubscribers)
	allUnsubscribed := make(chan struct{})
	broadcasterStopped := make(chan struct{})

	// start broadcasting in the background
	go func() {
		for {
			select {
			case <-allUnsubscribed:
				close(broadcasterStopped)
				return
			default:
				_ = b.Broadcast("something")
			}
		}
	}()

	// concurrently subscribe a couple of times
	go func() {
		for range nrOfSubscribers {
			pseudoRandomSleep()
			subscribers <- b.Subscribe()
		}
		close(subscribers)
	}()

	// for each subscriber, wait to receive one message and then unsubscribe
	go func() {
		for s := range subscribers {
			pseudoRandomSleep()
			<-s.Events()
			s.Stop()
		}
		close(allUnsubscribed)
	}()

	<-broadcasterStopped
}

func TestBroadcasterSendTimeout(t *testing.T) {
	tests := []struct {
		sendTimeout       time.Duration
		waitBeforeReceive time.Duration
		expectErr         bool
	}{
		{
			sendTimeout:       time.Second,
			waitBeforeReceive: time.Microsecond,
			expectErr:         false,
		},
		{
			sendTimeout:       time.Microsecond,
			waitBeforeReceive: time.Second,
			expectErr:         true,
		},
	}

	for _, test := range tests {
		t.Run("", func(t *testing.T) {
			b := broadcast.Broadcaster[string]{
				SendTimeout: &test.sendTimeout,
			}

			sub := b.Subscribe()
			defer sub.Stop()
			done := make(chan struct{})

			time.AfterFunc(test.waitBeforeReceive, func() {
				assert.Equal(t, "some-data", <-sub.Events())
				close(done)
			})

			err := b.Broadcast("some-data")
			if test.expectErr {
				assert.ErrorContains(t, err, "not ready to receive")
			} else {
				require.NoError(t, err)

				// If we expect the broadcast to succeed, the receiver should receive a message and we want to wait for the
				// assertion on its content.
				<-done
			}
		})
	}
}

func collectAll[T any](ch chan T) []T {
	res := []T{}
	for {
		select {
		case item := <-ch:
			res = append(res, item)
		case <-time.After(time.Microsecond * 100):
			return res
		}
	}
}

func ptr[T any](v T) *T { return &v }

func pseudoRandomSleep() {
	time.Sleep(time.Microsecond * time.Duration(rand.IntN(1000)))
}
