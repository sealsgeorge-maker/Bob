package debounce

import (
	"sync"
	"time"
)

const (
	defaultTimeout = time.Second
	defaultMaxHits = 1
)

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
		s.mu.Unlock()
		return s.callFn(fn)
	}

	s.errCh = make(chan error)
	s.timer = time.AfterFunc(s.timeout, func() {
		err := s.callFn(fn)
		s.mu.Lock()
		s.errCh <- err
		s.mu.Unlock()
	})

	err := s.errCh
	s.mu.Unlock()
	return <-err
}

// callFn will lock the mutex so that calls to Do while the debounced function
// is running will block. This ensures the best consistency and the best LIFO behavior.
// This behavior may cause a queue of Do calls to build up. Users of the Debouncer must make sure
// that the debounced function is fast and does not block for long periods of time.
func (s *Debouncer) callFn(fn func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	return fn()
}
