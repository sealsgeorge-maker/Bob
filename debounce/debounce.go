package debounce

import (
	"sync"
	"time"
)

const (
	defaultTimeout = time.Second
	defaultMaxHits = 3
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
