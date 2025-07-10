package network

import (
	"fmt"
	"net/http"
	"time"

	"github.com/sirupsen/logrus"
)

type RateLimitTransport struct {
	transport     http.RoundTripper
	fallbackDelay time.Duration
	retriesCount  int
}

// Option defines a function type for configuring rateLimitTransport
type RateLimitTransportOption func(*RateLimitTransport)

// WithFallbackDelay sets the fallback delay for rate limiting
func WithFallbackDelay(delay time.Duration) RateLimitTransportOption {
	return func(rlt *RateLimitTransport) {
		rlt.fallbackDelay = delay
	}
}

// WithRetriesCount sets the number of retries
func WithRetriesCount(count int) RateLimitTransportOption {
	return func(rlt *RateLimitTransport) {
		rlt.retriesCount = count
	}
}

// NewRateLimitTransport creates a new rateLimitTransport with options
func NewRateLimitTransport(transport http.RoundTripper, opts ...RateLimitTransportOption) *RateLimitTransport {
	// Set sensible defaults
	rlt := &RateLimitTransport{
		transport:     transport,
		fallbackDelay: 1 * time.Minute, // default fallback delay
		retriesCount:  5,               // default retry count
	}

	// Apply options
	for _, opt := range opts {
		opt(rlt)
	}

	return rlt
}

func (r *RateLimitTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	logger := logrus.
		WithFields(logrus.Fields{
			"context": "ratelimit-requester-gitlab-request",
			"url":     req.URL.String(),
			"method":  req.Method,
		})

	// Worst case would be the configured timeout from reverse proxy * retriesCount
	for i := 0; i < r.retriesCount; i++ {
		res, rateLimitDuration, err := r.roundTrip(req, logger)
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

func (r *RateLimitTransport) roundTrip(req *http.Request, logger *logrus.Entry) (*http.Response, *time.Duration, error) {
	res, err := r.transport.RoundTrip(req)
	if err != nil {
		return nil, nil, fmt.Errorf("couldn't execute %s against %s: %w", req.Method, req.URL, err)
	}

	// The request passed and we got some non rate limited response
	if res.StatusCode != http.StatusTooManyRequests {
		return res, nil, nil
	}

	rateLimitResetTimeValue := res.Header.Get(rateLimitResetTimeHeader)
	if rateLimitResetTimeValue == "" {
		// if we get a 429 but don't have a rate limit reset header we just return the response
		// since we can't know how much to wait for the rate limit to reset
		return res, nil, nil
	}

	resetTime, err := time.Parse(time.RFC1123, rateLimitResetTimeValue)
	if err != nil {
		// If we can't parse the rate limit reset header there's something wrong with it
		// we shouldn't fail, to avoid a case where a misconfiguration in the reverse proxy can cause
		// all runners to stop working. Wait for the configured fallback instead
		logger.
			WithError(err).
			WithFields(logrus.Fields{
				"header":      rateLimitResetTimeHeader,
				"headerValue": rateLimitResetTimeValue,
			}).
			Warnln("Couldn't parse rate limit header, falling back")
		return res, &r.fallbackDelay, nil
	}

	resetDuration := time.Until(resetTime)
	return res, &resetDuration, nil
}
