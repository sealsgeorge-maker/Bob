//go:build !integration

package network

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jpillora/backoff"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

func TestNewRetryRequester(t *testing.T) {
	t.Parallel()
	apiRequestCollector := NewAPIRequestsCollector()
	rl := newRetryRequester(http.DefaultClient, apiRequestCollector)

	assert.Equal(t, apiRequestCollector, rl.apiRequestCollector)
	assert.Equal(t, rl.client, http.DefaultClient)
	assert.Equal(t, rl.retriesCount, defaultRateLimitRetriesCount)
	assert.NotNil(t, rl.logger)
}

func TestRetryRequester_Do(t *testing.T) {
	t.Parallel()

	cancelledCtx, cancel := context.WithCancel(t.Context())
	cancel()

	type expectations struct {
		err        error
		duration   time.Duration
		statusCode int
	}

	testCases := []struct {
		name         string
		request      *http.Request
		setup        func(tb testing.TB) requester
		expectations expectations
	}{
		{
			name:    "success",
			request: httptest.NewRequest(http.MethodGet, "http://example.com", nil),
			setup: func(tb testing.TB) requester {
				tb.Helper()
				mr := newMockRequester(t)
				mr.On("Do", mock.Anything).Once().Return(&http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader("ok")),
				}, nil)
				return mr
			},
			expectations: expectations{
				statusCode: http.StatusOK,
			},
		},
		{
			name:    "client error",
			request: httptest.NewRequest(http.MethodGet, "http://example.com", nil),
			setup: func(tb testing.TB) requester {
				tb.Helper()
				mr := newMockRequester(t)
				mr.On("Do", mock.Anything).Once().Return(nil, errors.New("client error"))
				return mr
			},
			expectations: expectations{
				err: fmt.Errorf("couldn't execute %s against %s: %w", http.MethodGet, "http://example.com", errors.New("client error")),
			},
		},
		{
			name:    "non retry-able status code",
			request: httptest.NewRequest(http.MethodGet, "http://example.com", nil),
			setup: func(tb testing.TB) requester {
				tb.Helper()
				mr := newMockRequester(t)
				mr.On("Do", mock.Anything).Once().Return(&http.Response{
					StatusCode: http.StatusBadRequest,
					Body:       io.NopCloser(strings.NewReader("bad request")),
				}, nil)
				return mr
			},
			expectations: expectations{
				statusCode: http.StatusBadRequest,
			},
		},
		{
			name:    "retry-able status code",
			request: httptest.NewRequest(http.MethodPost, "http://example.com", strings.NewReader("somebody")),
			setup: func(tb testing.TB) requester {
				tb.Helper()
				mr := newMockRequester(t)
				createRetryResponse := func() *http.Response {
					return &http.Response{
						StatusCode: http.StatusInternalServerError,
						Body:       io.NopCloser(strings.NewReader("error")),
						Header:     http.Header{},
					}
				}
				call1 := mr.On("Do", mock.Anything).Twice().Return(createRetryResponse(), nil)
				call2 := mr.On("Do", mock.MatchedBy(func(req *http.Request) bool {
					rawBytes, _ := io.ReadAll(req.Body)
					return string(rawBytes) == "somebody"
				})).Once().Return(&http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader("ok")),
				}, nil)
				call2.NotBefore(call1)
				return mr
			},
			expectations: expectations{
				duration:   200 * time.Millisecond,
				statusCode: http.StatusOK,
			},
		},
		{
			name:    "with reset header",
			request: httptest.NewRequest(http.MethodPost, "http://example.com", strings.NewReader("somebody")),
			setup: func(tb testing.TB) requester {
				tb.Helper()
				mr := newMockRequester(t)
				createRetryResponse := func() *http.Response {
					res := &http.Response{
						StatusCode: http.StatusTooManyRequests,
						Header:     http.Header{},
						Body:       io.NopCloser(strings.NewReader("rate limited")),
					}
					res.Header.Set(rateLimitResetTimeHeader, time.Now().Add(2*time.Second).Format(time.RFC1123))
					return res
				}
				call1 := mr.On("Do", mock.Anything).Twice().Return(createRetryResponse(), nil)
				call2 := mr.On("Do", mock.MatchedBy(func(req *http.Request) bool {
					rawBytes, _ := io.ReadAll(req.Body)
					return string(rawBytes) == "somebody"
				})).Once().Return(&http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader("ok")),
				}, nil)
				call2.NotBefore(call1)
				return mr
			},
			expectations: expectations{
				duration:   2 * time.Second,
				statusCode: http.StatusOK,
			},
		},
		{
			name:    "invalid reset header",
			request: httptest.NewRequest(http.MethodPost, "http://example.com", strings.NewReader("somebody")),
			setup: func(tb testing.TB) requester {
				tb.Helper()
				mr := newMockRequester(t)
				createRetryResponse := func() *http.Response {
					res := &http.Response{
						StatusCode: http.StatusTooManyRequests,
						Header:     http.Header{},
						Body:       io.NopCloser(strings.NewReader("rate limited")),
					}
					res.Header.Set(rateLimitResetTimeHeader, "invalid")
					return res
				}
				call1 := mr.On("Do", mock.Anything).Twice().Return(createRetryResponse(), nil)
				call2 := mr.On("Do", mock.MatchedBy(func(req *http.Request) bool {
					rawBytes, _ := io.ReadAll(req.Body)
					return string(rawBytes) == "somebody"
				})).Once().Return(&http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader("ok")),
				}, nil)
				call2.NotBefore(call1)
				return mr
			},
			expectations: expectations{
				duration:   backOffMinDelay,
				statusCode: http.StatusOK,
			},
		},
		{
			name:    "with retry header",
			request: httptest.NewRequest(http.MethodPost, "http://example.com", strings.NewReader("somebody")),
			setup: func(tb testing.TB) requester {
				tb.Helper()
				mr := newMockRequester(t)
				createRetryResponse := func() *http.Response {
					res := &http.Response{
						StatusCode: http.StatusTooManyRequests,
						Header:     http.Header{},
						Body:       io.NopCloser(strings.NewReader("rate limited")),
					}
					res.Header.Set(retryAfterHeader, "1")
					return res
				}
				call1 := mr.On("Do", mock.Anything).Twice().Return(createRetryResponse(), nil)
				call2 := mr.On("Do", mock.MatchedBy(func(req *http.Request) bool {
					rawBytes, _ := io.ReadAll(req.Body)
					return string(rawBytes) == "somebody"
				})).Once().Return(&http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader("ok")),
				}, nil)
				call2.NotBefore(call1)
				return mr
			},
			expectations: expectations{
				duration:   2 * time.Second,
				statusCode: http.StatusOK,
			},
		},
		{
			name:    "with invalid retry header",
			request: httptest.NewRequest(http.MethodPost, "http://example.com", strings.NewReader("somebody")),
			setup: func(tb testing.TB) requester {
				tb.Helper()
				mr := newMockRequester(t)
				createRetryResponse := func() *http.Response {
					res := &http.Response{
						StatusCode: http.StatusTooManyRequests,
						Header:     http.Header{},
						Body:       io.NopCloser(strings.NewReader("rate limited")),
					}
					res.Header.Set(retryAfterHeader, "invalid")
					return res
				}
				call1 := mr.On("Do", mock.Anything).Twice().Return(createRetryResponse(), nil)
				call2 := mr.On("Do", mock.MatchedBy(func(req *http.Request) bool {
					rawBytes, _ := io.ReadAll(req.Body)
					return string(rawBytes) == "somebody"
				})).Once().Return(&http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader("ok")),
				}, nil)
				call2.NotBefore(call1)
				return mr
			},
			expectations: expectations{
				duration:   backOffMinDelay,
				statusCode: http.StatusOK,
			},
		},
		{
			name:    "request ctx cancellation",
			request: httptest.NewRequestWithContext(cancelledCtx, http.MethodPost, "http://example.com", strings.NewReader("somebody")),
			setup: func(tb testing.TB) requester {
				tb.Helper()
				mr := newMockRequester(t)
				res := &http.Response{
					StatusCode: http.StatusTooManyRequests,
					Body:       io.NopCloser(strings.NewReader("rate limited")),
					Header:     http.Header{},
				}
				mr.On("Do", mock.Anything).Once().Return(res, nil)
				return mr
			},
			expectations: expectations{
				err: context.Canceled,
			},
		},
		{
			name:    "retries exhausted",
			request: httptest.NewRequest(http.MethodPost, "http://example.com", strings.NewReader("somebody")),
			setup: func(tb testing.TB) requester {
				mr := newMockRequester(t)
				// Create response bodies that can be closed multiple times
				// Each retry attempt should close the previous response body
				createResponse := func() *http.Response {
					return &http.Response{
						StatusCode: http.StatusTooManyRequests,
						Body:       io.NopCloser(strings.NewReader("too many requests")),
						Header:     http.Header{},
					}
				}
				mr.On("Do", mock.Anything).Times(3).Return(createResponse(), nil)
				return mr
			},
			expectations: expectations{
				statusCode: http.StatusTooManyRequests,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			mr := tc.setup(t)
			rlr := newRetryRequester(mr, NewAPIRequestsCollector())
			rlr.retriesCount = 3
			logger, _ := test.NewNullLogger()
			rlr.logger = logger

			start := time.Now()
			res, err := rlr.Do(tc.request)
			timeTaken := time.Since(start)

			if tc.expectations.duration != 0 {
				assert.InDelta(t, tc.expectations.duration, timeTaken, float64(time.Second))
			}

			if tc.expectations.err != nil {
				assert.Error(t, err)
				assert.ErrorContains(t, err, tc.expectations.err.Error())
			} else {
				assert.NoError(t, err)
				assert.NotNil(t, res)
				assert.Equal(t, tc.expectations.statusCode, res.StatusCode)
			}
		})
	}
}

func TestRetryRequester_Do_BodyCopiedBetweenRequests(t *testing.T) {
	t.Parallel()

	requestCount := 0
	testServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			requestCount++
			r.Body.Close()
		}()

		if requestCount <= 2 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}

		body, err := io.ReadAll(r.Body)

		assert.NoError(t, err)
		assert.Equal(t, "somebody", string(body))

		_, err = w.Write(body)
		assert.NoError(t, err)
	}))
	defer testServer.Close()

	rlr := newRetryRequester(http.DefaultClient, NewAPIRequestsCollector())
	rlr.retriesCount = 5
	logger, _ := test.NewNullLogger()
	rlr.logger = logger

	req, err := http.NewRequest(http.MethodPost, testServer.URL, strings.NewReader("somebody"))
	assert.NoError(t, err)

	res, err := rlr.Do(req)
	assert.NoError(t, err)
	assert.NotNil(t, res)
	assert.Equal(t, http.StatusOK, res.StatusCode)

	body, err := io.ReadAll(res.Body)
	res.Body.Close()
	assert.NoError(t, err)
	assert.Equal(t, "somebody", string(body))
	assert.Equal(t, 4, requestCount)
}

func TestRetryRequester_Do_ResponseBodyClosedOnRetry(t *testing.T) {
	t.Parallel()

	// Track how many times response bodies were read/closed
	bodiesRead := 0
	bodiesClosed := 0
	requestCount := 0

	testServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestCount++
		r.Body.Close()

		if requestCount <= 3 {
			// Return 429 for first 3 requests to trigger retries
			w.WriteHeader(http.StatusTooManyRequests)
			// Write some response body content
			_, _ = w.Write([]byte("rate limited"))
			return
		}

		// Final successful request
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("success"))
	}))
	defer testServer.Close()

	// Create a custom HTTP client that tracks body reads/closes
	transport := &trackingTransport{
		base:          http.DefaultTransport,
		bodiesRead:    &bodiesRead,
		bodiesClosed:  &bodiesClosed,
	}
	client := &http.Client{Transport: transport}

	rlr := newRetryRequester(client, NewAPIRequestsCollector())
	rlr.retriesCount = 5
	logger, _ := test.NewNullLogger()
	rlr.logger = logger

	req, err := http.NewRequest(http.MethodGet, testServer.URL, nil)
	assert.NoError(t, err)

	res, err := rlr.Do(req)
	assert.NoError(t, err)
	assert.NotNil(t, res)
	assert.Equal(t, http.StatusOK, res.StatusCode)

	// Read and close the final response
	body, err := io.ReadAll(res.Body)
	res.Body.Close()
	assert.NoError(t, err)
	assert.Equal(t, "success", string(body))

	// Verify we made 4 requests (3 retries + 1 success)
	assert.Equal(t, 4, requestCount)

	// Verify that intermediate response bodies were read (drained) and closed
	// We should have 3 intermediate responses that were drained + 1 final response we read
	assert.GreaterOrEqual(t, bodiesRead, 3, "intermediate response bodies should be drained")
	assert.GreaterOrEqual(t, bodiesClosed, 3, "intermediate response bodies should be closed")
}

// trackingTransport wraps http.RoundTripper to track body operations
type trackingTransport struct {
	base         http.RoundTripper
	bodiesRead   *int
	bodiesClosed *int
}

func (t *trackingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}

	// Wrap the response body to track reads and closes
	resp.Body = &trackingReadCloser{
		ReadCloser:   resp.Body,
		bodiesRead:   t.bodiesRead,
		bodiesClosed: t.bodiesClosed,
	}

	return resp, nil
}

// trackingReadCloser wraps io.ReadCloser to track operations
type trackingReadCloser struct {
	io.ReadCloser
	bodiesRead   *int
	bodiesClosed *int
	hasRead      bool
}

func (t *trackingReadCloser) Read(p []byte) (n int, err error) {
	n, err = t.ReadCloser.Read(p)
	if n > 0 && !t.hasRead {
		*t.bodiesRead++
		t.hasRead = true
	}
	return n, err
}

func (t *trackingReadCloser) Close() error {
	*t.bodiesClosed++
	return t.ReadCloser.Close()
}

func TestRetryRequester_calculateWaitTime(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name             string
		setup            func(tb testing.TB) *http.Response
		expectedDuration time.Duration
	}{
		{
			name: "valid reset time",
			setup: func(tb testing.TB) *http.Response {
				res := &http.Response{
					Header: http.Header{},
				}
				res.Header.Set(rateLimitResetTimeHeader, time.Now().Add(2*time.Minute).Format(time.RFC1123))
				return res
			},
			expectedDuration: 2 * time.Minute,
		},
		{
			name: "fallback to retry time",
			setup: func(tb testing.TB) *http.Response {
				res := &http.Response{
					Header: http.Header{},
				}
				res.Header.Set(rateLimitResetTimeHeader, "invalid time")
				res.Header.Set(retryAfterHeader, "120")
				return res
			},
			expectedDuration: 2 * time.Minute,
		},
		{
			name: "valid retry time",
			setup: func(tb testing.TB) *http.Response {
				res := &http.Response{
					Header: http.Header{},
				}
				res.Header.Set(retryAfterHeader, "120")
				return res
			},
			expectedDuration: 2 * time.Minute,
		},
		{
			name: "fallback to provided backoff",
			setup: func(tb testing.TB) *http.Response {
				res := &http.Response{
					Header: http.Header{},
				}
				res.Header.Set(rateLimitResetTimeHeader, "invalid time")
				res.Header.Set(retryAfterHeader, "invalid time")
				return res
			},
			expectedDuration: 100 * time.Millisecond,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			logger, _ := test.NewNullLogger()
			rtr := newRetryRequester(nil, NewAPIRequestsCollector())
			rtr.logger = logger
			duration := rtr.calculateWaitTime(tc.setup(t), &backoff.Backoff{})

			assert.InDelta(t, tc.expectedDuration, duration, float64(time.Second))
		})
	}
}

func TestShouldRetryRequest(t *testing.T) {
	t.Parallel()

	for status, shouldRetry := range map[int]bool{
		http.StatusRequestTimeout:      true,
		http.StatusTooManyRequests:     true,
		http.StatusInternalServerError: true,
		http.StatusBadGateway:          true,
		http.StatusServiceUnavailable:  true,
		http.StatusGatewayTimeout:      true,
		515:                            true,
		http.StatusOK:                  false,
		http.StatusPermanentRedirect:   false,
	} {
		t.Run(fmt.Sprintf("status: %d should be retried: %v", status, shouldRetry), func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, shouldRetryRequest(&http.Response{StatusCode: status}), shouldRetry)
		})
	}
}

func TestNormalizedURI(t *testing.T) {
	t.Parallel()

	normalizeURItestCases := []struct {
		requestPath string
		expect      string
	}{
		{
			requestPath: "/",
			expect:      "/",
		},
		{
			requestPath: "/runners",
			expect:      "/runners",
		},
		{
			requestPath: "/runners/verify",
			expect:      "/runners/verify",
		},
		{
			requestPath: "/jobs/12345",
			expect:      "/jobs/{id}",
		},
		{
			requestPath: "/jobs/12345/trace",
			expect:      "/jobs/{id}/trace",
		},
		{
			requestPath: "/1",
			expect:      "/{id}",
		},
		{
			requestPath: "/1/2/3",
			expect:      "/{id}/{id}/{id}",
		},
		{
			requestPath: "/1/",
			expect:      "/{id}/",
		},
	}

	for _, tc := range normalizeURItestCases {
		t.Run(fmt.Sprintf("%s from %s", tc.requestPath, tc.expect), func(t *testing.T) {
			t.Parallel()

			res := normalizedURI(tc.requestPath)

			assert.Equal(t, tc.expect, res)
		})
	}
}
