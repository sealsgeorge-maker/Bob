//go:build !integration

package circuitbreaker

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

const (
	testThreshold   = 3
	testOpenTimeout = 30 * time.Second
)

func TestBreaker_TripsAfterThreshold(t *testing.T) {
	b := New(testThreshold, testOpenTimeout)
	for i := 0; i < testThreshold-1; i++ {
		assert.False(t, b.RecordFailure(), "stays closed before the threshold")
		assert.True(t, b.Allow(), "closed breaker allows requests")
	}
	assert.True(t, b.RecordFailure(), "threshold failure trips the breaker")
	assert.False(t, b.Allow(), "open breaker blocks requests")
}

func TestBreaker_SuccessResetsFailureCount(t *testing.T) {
	b := New(testThreshold, testOpenTimeout)
	for i := 0; i < testThreshold-1; i++ {
		b.RecordFailure()
	}
	b.RecordSuccess()
	// A reset counter means it takes another full threshold to trip.
	for i := 0; i < testThreshold-1; i++ {
		assert.False(t, b.RecordFailure())
	}
	assert.True(t, b.RecordFailure())
}

func TestBreaker_HalfOpenTrialAfterTimeout(t *testing.T) {
	now := time.Now()
	b := New(testThreshold, testOpenTimeout, WithClock(func() time.Time { return now }))
	for i := 0; i < testThreshold; i++ {
		b.RecordFailure()
	}

	assert.False(t, b.Allow(), "blocks requests before the open timeout elapses")
	now = now.Add(testOpenTimeout + time.Second)
	assert.True(t, b.Allow(), "allows a single trial request after the timeout")
	assert.False(t, b.Allow(), "no second concurrent trial while half-open")
}

func TestBreaker_HalfOpenTrialSuccessCloses(t *testing.T) {
	now := time.Now()
	b := New(testThreshold, testOpenTimeout, WithClock(func() time.Time { return now }))
	for i := 0; i < testThreshold; i++ {
		b.RecordFailure()
	}
	now = now.Add(testOpenTimeout + time.Second)
	assert.True(t, b.Allow(), "trial request")

	assert.True(t, b.RecordSuccess(), "a successful trial request reports recovery")
	assert.True(t, b.Allow(), "closed after a successful trial request")
	assert.Equal(t, Closed, b.State())

	// A success while already closed is not a recovery.
	assert.False(t, b.RecordSuccess(), "a success in the closed state does not report recovery")
}

func TestBreaker_HalfOpenTrialFailureReopens(t *testing.T) {
	now := time.Now()
	b := New(testThreshold, testOpenTimeout, WithClock(func() time.Time { return now }))
	for i := 0; i < testThreshold; i++ {
		b.RecordFailure()
	}
	now = now.Add(testOpenTimeout + time.Second)
	assert.True(t, b.Allow(), "trial request")

	assert.True(t, b.RecordFailure(), "a failed trial request reopens the breaker")
	assert.False(t, b.Allow(), "blocks requests again after reopening")
	// The cooldown restarts from the reopen, so another trial is allowed later.
	now = now.Add(testOpenTimeout + time.Second)
	assert.True(t, b.Allow())
}
