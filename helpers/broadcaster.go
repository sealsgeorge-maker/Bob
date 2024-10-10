package helpers

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// BroadcasterSendTimeout is the maximum time we wait for one receiver to accept a message.
const BroadcasterSendTimeout = time.Millisecond

// Broadcaster can broadcast data across an arbitrary number of subscribers.
type Broadcaster[T any] struct {
	sync.RWMutex
	subscribers []chan T

	// SendTimeout is the duration Broadcaster waits for a subscriber to accept a message. By default Broadcaster waits
	// [BroadcasterSendTimeout], but that can be overwritten here.
	// This is a per-subscriber timeout; if a Broadcaster has 10 subscribers, worst case a single Broadcast call might
	// take up to 10 x SendTimeout.
	SendTimeout *time.Duration
}

// Subscribe returns a unbuffered channel which a subscriber can read broadcasted data from.
func (b *Broadcaster[T]) Subscribe() <-chan T {
	return b.SubscribeBuffered(0)
}

// SubscribeBuffered returns a buffered channel which a subscriber can read broadcasted data from.
func (b *Broadcaster[T]) SubscribeBuffered(bufferSize int) <-chan T {
	ch := make(chan T, bufferSize)

	b.Lock()
	b.subscribers = append(b.subscribers, ch)
	b.Unlock()

	return ch
}

// Broadcast broadcasts data to all subscribers. If a subscriber is not able to read from their channel in time, the
// message will be dropped and this issue will be recorded. Broadcaster still attempts to send the message to all other
// subscribers. If there were any sending issues recorded, those are all returned as an error.
func (b *Broadcaster[T]) Broadcast(payload T) error {
	return b.broadcast(payload, false)
}

// BroadcastAndClose broadcasts data just like [Broadcast] but also closes each subscriber's channel.
// Note: any broadcast after BroadcastAndClose will result in a panic.
func (b *Broadcaster[T]) BroadcastAndClose(payload T) error {
	return b.broadcast(payload, true)
}

func (b *Broadcaster[T]) broadcast(payload T, closeSubscribers bool) error {
	var err error
	var sendTimeout = BroadcasterSendTimeout

	if b.SendTimeout != nil {
		sendTimeout = *b.SendTimeout
	}

	subscribers := func() []chan T {
		b.RLock()
		defer b.RUnlock()
		return b.subscribers
	}()

	for _, s := range subscribers {
		select {
		case s <- payload:
		case <-time.After(sendTimeout):
			err = errors.Join(err, fmt.Errorf("subscriber %p not ready to receive in time", s))
		}

		if closeSubscribers {
			close(s)
		}
	}

	return err
}
