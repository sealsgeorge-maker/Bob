package network

import (
	"fmt"
	"net/http"
	"time"

	"github.com/sirupsen/logrus"
)

const (
	defaultFallBackDelay = 1 * time.Minute
	defaultRetriesCount  = 5
)

// roundTripper used for generating mocks for http.RoundTripper.
type roundTripper interface {
	http.RoundTripper
}

// RetryTransport is an http.RoundTripper implementation that
// retries requests when requests are rate limited with retry header.
type RetryTransport struct {
	transport     http.RoundTripper
	fallbackDelay time.Duration
	retriesCount  int
}

// RetryTransportOption sets an optional configuration property
// for the RetryTransport.
type RetryTransportOption func(*RetryTransport)

// WithFallbackDelay sets the fallback delay for rate limiting.
func WithFallbackDelay(delay time.Duration) RetryTransportOption {
	return func(rt *RetryTransport) {
		rt.fallbackDelay = delay
	}
}

// WithRetriesCount sets the number of retries.
func WithRetriesCount(count int) RetryTransportOption {
	return func(rlt *RetryTransport) {
		rlt.retriesCount = count
	}
}

// NewRetryTransport creates a new RetryRoundTripper with options.
func NewRetryTransport(transport http.RoundTripper, opts ...RetryTransportOption) *RetryTransport {
	rt := &RetryTransport{
		transport:     transport,
		fallbackDelay: defaultFallBackDelay,
		retriesCount:  defaultRetriesCount,
	}

	for _, opt := range opts {
		opt(rt)
	}

	return rt
}

// RoundTrip implements the http.RoundTripper interface.
func (rt *RetryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	logger := logrus.
		WithFields(logrus.Fields{
			"context": "ratelimit-requester-gitlab-request",
			"url":     req.URL.String(),
			"method":  req.Method,
		})

	for i := 0; i < rt.retriesCount; i++ {
		res, rateLimitDuration, err := rt.roundTrip(req, logger)
		if rateLimitDuration == nil {
			return res, err
		}

		logger.
			WithField("duration", *rateLimitDuration).
			Infoln("Sleeping due to rate limit")
		// In some rare cases where the network is slow or the machine hosting
		// the runner is resource constrained by the time we get the header
		// it might be in the past, but that's ok since sleep will return immediately
		time.Sleep(*rateLimitDuration)

		if req.GetBody != nil {
			body, err := req.GetBody()
			if err != nil {
				return nil, fmt.Errorf("failed to get body: %w", err)
			}

			req.Body = body
		}
	}

	return nil, errRateLimitGaveUp
}

func (rt *RetryTransport) roundTrip(req *http.Request, logger *logrus.Entry) (*http.Response, *time.Duration, error) {
	res, err := rt.transport.RoundTrip(req)
	if err != nil {
		return nil, nil, fmt.Errorf("couldn't execute %s against %s: %w", req.Method, req.URL, err)
	}

	if res.StatusCode != http.StatusTooManyRequests {
		return res, nil, nil
	}

	rateLimitResetTimeValue := res.Header.Get(rateLimitResetTimeHeader)
	if rateLimitResetTimeValue == "" {
		return res, nil, nil
	}

	resetTime, err := time.Parse(time.RFC1123, rateLimitResetTimeValue)
	if err != nil {
		logger.
			WithError(err).
			WithFields(logrus.Fields{
				"header":      rateLimitResetTimeHeader,
				"headerValue": rateLimitResetTimeValue,
			}).
			Warnln("Couldn't parse rate limit header, falling back")
		return res, &rt.fallbackDelay, nil
	}

	resetDuration := time.Until(resetTime)
	return res, &resetDuration, nil
}
