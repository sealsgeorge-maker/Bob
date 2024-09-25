package debounce

import (
	"sync"
	"time"
)

const (
	defaultTimeout = time.Second
	defaultMaxHits = 3
)

// Debouncer is a time and hit based debouncer. If the number of hits are reached
// both the hits and timer are reset and the function is called. If the hits are not reached
// when Do is called a new timer is started for the last call and the previous call is canceled.
// Such a call will return a nil error. The new function call will block until either a new call is made
// or the timer expires. Until the timer expires the last function call will block.
// While a function call is running further calls to Do will block until the function call is done.
type Debouncer struct {
	mu sync.Mutex

	timeout time.Duration
	maxHits int

	hits  int
	timer *time.Timer
	errCh chan error
}

func New(timeout time.Duration, maxHits int) *Debouncer {
	if timeout <= 0 {
		timeout = defaultTimeout
	}

	if maxHits <= 0 {
		maxHits = defaultMaxHits
	}

	return &Debouncer{
		timeout: timeout,
		maxHits: maxHits,
	}
}

// Do calls the given function in a fashion that it will only be called if the number of hits
// is or a timeout is reached.
func (s *Debouncer) Do(fn func() error) error {
	s.mu.Lock()

	if s.errCh != nil {
		close(s.errCh)
		s.errCh = nil
	}

	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}

	s.hits++
	if s.hits >= s.maxHits {
		s.hits = 0
		defer s.mu.Unlock()
		return fn()
	}

	s.errCh = make(chan error)
	s.timer = time.AfterFunc(s.timeout, func() {
		s.mu.Lock()
		s.errCh <- fn()
		s.mu.Unlock()
	})

	err := s.errCh
	s.mu.Unlock()
	return <-err
}
