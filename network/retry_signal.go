package network

import (
	"context"
	"sync/atomic"
)

type retriedKey struct{}

// WithRetryTracker returns a derived context carrying an atomic flag the
// network retry layer will set if any request made under that context had to
// be retried (i.e. the initial response was a retriable status such as 429 or
// a 5xx).
//
// Callers can install a tracker, perform a request through the network
// client, then read the flag to know whether the request completed cleanly on
// the first try or only succeeded because of retries. A retried request is
// not evidence of server capacity (the server explicitly declined the first
// attempt), and callers should treat the outcome accordingly.
func WithRetryTracker(ctx context.Context) (context.Context, *atomic.Bool) {
	flag := &atomic.Bool{}
	return context.WithValue(ctx, retriedKey{}, flag), flag
}

func retryTrackerFromContext(ctx context.Context) *atomic.Bool {
	if ctx == nil {
		return nil
	}
	f, _ := ctx.Value(retriedKey{}).(*atomic.Bool)
	return f
}
