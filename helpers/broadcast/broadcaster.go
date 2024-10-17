package broadcast

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"
)

// SendTimeout is the maximum time we wait for one receiver to accept a message.
const SendTimeout = time.Millisecond

// Broadcaster can broadcast data across an arbitrary number of subscribers.
type Broadcaster[T any] struct {
	sync.RWMutex
	subscribers []*Subscription[T]

	// SendTimeout is the duration Broadcaster waits for a subscriber to accept a message. By default Broadcaster waits
	// broadcast.SendTimeout, but that can be overwritten here.
	// This is a per-subscriber timeout; messages to subscribers are send out concurrently, thus the overall send duration
	// should at max be roughly SendTimeout.
	SendTimeout *time.Duration
}

// Subscription allows subscribers to receive events or unsubscribe again.
type Subscription[T any] struct {
	ch   chan T
	stop func()
}

// Subscribe returns a BroadcasterSubscription for receivers to receive broadcasted events or unsubscribe from the
// broadcaster again.
func (b *Broadcaster[T]) Subscribe() *Subscription[T] {
	s := &Subscription[T]{}
	s.ch = make(chan T)
	s.stop = func() { b.unsubscribe(s) }

	b.Lock()
	b.subscribers = append(b.subscribers, s)
	b.Unlock()

	return s
}

// Broadcast broadcasts data to all subscribers. If a subscriber is not able to read from their channel in time, the
// message will be dropped and this issue will be recorded. Broadcaster still attempts to send the message to all other
// subscribers. If there were any sending issues recorded, those are all returned as an error.
func (b *Broadcaster[T]) Broadcast(payload T) error {
	sendTimeout := SendTimeout
	if b.SendTimeout != nil {
		sendTimeout = *b.SendTimeout
	}

	b.RLock()
	subscribers := slices.Clone(b.subscribers)
	b.RUnlock()

	l := len(subscribers)
	errs := make([]error, l)
	wg := sync.WaitGroup{}
	wg.Add(l)
	for i, s := range subscribers {
		go func(i int, s *Subscription[T]) {
			defer wg.Done()
			errs[i] = b.sendSingle(s, payload, sendTimeout)
		}(i, s)
	}
	wg.Wait()
	return errors.Join(errs...)
}

func (b *Broadcaster[T]) sendSingle(subscriber *Subscription[T], payload T, sendTimeout time.Duration) error {
	select {
	case subscriber.ch <- payload:
		return nil
	case <-time.After(sendTimeout):
		return fmt.Errorf("subscriber %p not ready to receive in time", subscriber)
	}
}

func (b *Broadcaster[T]) unsubscribe(subscription *Subscription[T]) {
	b.Lock()
	defer b.Unlock()

	b.subscribers = slices.DeleteFunc(b.subscribers, func(s *Subscription[T]) bool {
		return s == subscription
	})
}

// Events returns the channel subscribers can receive broadcasts on
func (s *Subscription[T]) Events() <-chan T {
	return s.ch
}

// Stop unsubscribes from the broadcast
func (s *Subscription[T]) Stop() {
	s.stop()
}
