package circuitbreaker

import (
	"sync"
	"time"
)

// State is the state of a Breaker.
type State int32

const (
	Closed   State = iota // requests flow normally
	Open                  // requests are blocked
	HalfOpen              // a single trial request is allowed through
)

// Breaker is a circuit breaker. It is safe for concurrent use.
type Breaker struct {
	threshold   int
	openTimeout time.Duration
	now         func() time.Time

	mu    sync.Mutex
	state State
	// failures counts consecutive failures and is only consulted in the Closed
	// state. The breaker is only ever re-entered into Closed via RecordSuccess,
	// which resets it to 0, so it is deliberately left untouched when opening.
	failures int
	openedAt time.Time
}

// Option configures a Breaker.
type Option func(*Breaker)

// WithClock overrides the time source. It is primarily useful in tests.
func WithClock(now func() time.Time) Option {
	return func(b *Breaker) { b.now = now }
}

// New returns a Breaker that opens after threshold consecutive failures and
// stays open for openTimeout before allowing a trial request.
func New(threshold int, openTimeout time.Duration, opts ...Option) *Breaker {
	b := &Breaker{
		threshold:   threshold,
		openTimeout: openTimeout,
		now:         time.Now,
	}
	for _, opt := range opts {
		opt(b)
	}
	return b
}

// Allow reports whether the next request may proceed. While open it returns
// false, except that once the cooldown has elapsed it permits a single trial
// request and moves to half-open.
func (b *Breaker) Allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch b.state {
	case Open:
		if b.now().Sub(b.openedAt) >= b.openTimeout {
			b.state = HalfOpen // hand out a single trial request
			return true
		}
		return false
	case HalfOpen:
		// A trial request is already in flight; block until it resolves.
		return false
	default: // Closed
		return true
	}
}

// RecordSuccess resets the breaker to the closed state and reports whether this
// success recovered it, i.e. closed it from the half-open state after a
// successful trial request.
func (b *Breaker) RecordSuccess() (recovered bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	recovered = b.state == HalfOpen
	b.failures = 0
	b.state = Closed
	return recovered
}

// RecordFailure registers a failure and reports whether it tripped the breaker
// open (either by reaching the threshold from closed, or by failing the
// half-open trial request).
func (b *Breaker) RecordFailure() (tripped bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch b.state {
	case HalfOpen:
		b.open() // trial request failed: reopen and restart the cooldown
		return true
	case Open:
		return false
	default: // Closed
		b.failures++
		if b.failures >= b.threshold {
			b.open()
			return true
		}
		return false
	}
}

// State returns the current breaker state.
func (b *Breaker) State() State {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state
}

// open moves the breaker to the open state and starts the cooldown. It does not
// reset failures (see the field comment): the counter is only read while Closed,
// and is reset there by RecordSuccess. The caller must hold b.mu.
func (b *Breaker) open() {
	b.state = Open
	b.openedAt = b.now()
}
