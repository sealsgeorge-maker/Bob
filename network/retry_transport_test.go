package network

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

func TestNewRetryTransport(t *testing.T) {
	type expectations struct {
		fallbackDelay time.Duration
		retriesCount  int
		transport     http.RoundTripper
	}
	mt := newMockRoundTripper(t)

	testCases := []struct {
		name         string
		transport    http.RoundTripper
		opts         []RetryTransportOption
		expectations expectations
	}{
		{
			name:      "with defaults",
			transport: mt,
			expectations: expectations{
				transport:     mt,
				fallbackDelay: 1 * time.Minute,
				retriesCount:  5,
			},
		},
		{
			name:      "with provided options",
			transport: mt,
			opts: []RetryTransportOption{
				WithFallbackDelay(30 * time.Second),
				WithRetriesCount(10),
			},
			expectations: expectations{
				fallbackDelay: 30 * time.Second,
				retriesCount:  10,
				transport:     mt,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			rt := NewRetryTransport(tc.transport, tc.opts...)

			assert.Equal(t, tc.expectations.transport, rt.transport)
			assert.Equal(t, tc.expectations.fallbackDelay, rt.fallbackDelay)
			assert.Equal(t, tc.expectations.retriesCount, rt.retriesCount)
		})
	}
}

func TestRetryTransport_RoundTrip(t *testing.T) {
	type expectations struct {
		response *http.Response
		err      error
	}
	testCases := []struct {
		name         string
		request      *http.Request
		setup        func(t *testing.T) http.RoundTripper
		expectations expectations
	}{
		{
			name:    "regular response",
			request: httptest.NewRequest(http.MethodGet, "http://example.com", nil),
			setup: func(t *testing.T) http.RoundTripper {
				mrt := newMockRoundTripper(t)
				mrt.On("RoundTrip", mock.Anything).Return(&http.Response{StatusCode: http.StatusOK}, nil).Once()
				return mrt
			},
			expectations: expectations{
				response: &http.Response{
					StatusCode: http.StatusOK,
				},
			},
		},
		{
			name:    "regular error",
			request: httptest.NewRequest(http.MethodGet, "http://example.com", nil),
			setup: func(t *testing.T) http.RoundTripper {
				mrt := newMockRoundTripper(t)
				mrt.On("RoundTrip", mock.Anything).Return(nil, errors.New("computer said no")).Once()
				return mrt
			},
			expectations: expectations{
				err: errors.New("computer said no"),
			},
		},
		{
			name:    "rate limited with no reset header",
			request: httptest.NewRequest(http.MethodGet, "http://example.com", nil),
			setup: func(t *testing.T) http.RoundTripper {
				mrt := newMockRoundTripper(t)
				mrt.On("RoundTrip", mock.Anything).Return(&http.Response{StatusCode: http.StatusTooManyRequests}, nil).Once()
				return mrt
			},
			expectations: expectations{
				response: &http.Response{
					StatusCode: http.StatusTooManyRequests,
				},
			},
		},
		{
			name:    "rate limited with malformed reset header",
			request: httptest.NewRequest(http.MethodGet, "http://example.com", nil),
			setup: func(t *testing.T) http.RoundTripper {
				mrt := newMockRoundTripper(t)
				res := &http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{}}
				res.Header.Set(rateLimitResetTimeHeader, "invalid time")
				mrt.On("RoundTrip", mock.Anything).Return(res, nil).Once()
				mrt.On("RoundTrip", mock.Anything).Return(&http.Response{StatusCode: http.StatusOK}, nil).Once()
				return mrt
			},
			expectations: expectations{
				response: &http.Response{
					StatusCode: http.StatusOK,
				},
			},
		},
		{
			name:    "rate limited with reset header",
			request: httptest.NewRequest(http.MethodGet, "http://example.com", nil),
			setup: func(t *testing.T) http.RoundTripper {
				mrt := newMockRoundTripper(t)
				res := &http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{}}
				res.Header.Set(rateLimitResetTimeHeader, time.Now().Add(100*time.Millisecond).Format(time.RFC1123))
				call1 := mrt.On("RoundTrip", mock.Anything).Return(res, nil).Twice()
				call2 := mrt.On("RoundTrip", mock.Anything).Return(&http.Response{StatusCode: http.StatusOK}, nil)
				call2.Once().NotBefore(call1)
				return mrt
			},
			expectations: expectations{
				response: &http.Response{
					StatusCode: http.StatusOK,
				},
			},
		},
		{
			name:    "rate limited with reset header request body",
			request: httptest.NewRequest(http.MethodGet, "http://example.com", strings.NewReader("somebody")),
			setup: func(t *testing.T) http.RoundTripper {
				mrt := newMockRoundTripper(t)
				res := &http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{}}
				res.Header.Set(rateLimitResetTimeHeader, time.Now().Add(100*time.Millisecond).Format(time.RFC1123))
				call1 := mrt.On("RoundTrip", mock.Anything).Return(res, nil).Twice()
				call2 := mrt.On("RoundTrip", mock.MatchedBy(func(req *http.Request) bool {
					rawBytes, _ := io.ReadAll(req.Body)
					return string(rawBytes) == "somebody"
				})).Return(&http.Response{StatusCode: http.StatusOK}, nil)
				call2.Once().NotBefore(call1)
				return mrt
			},
			expectations: expectations{
				response: &http.Response{
					StatusCode: http.StatusOK,
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			mt := tc.setup(t)
			rt := NewRetryTransport(mt, WithFallbackDelay(1*time.Millisecond), WithRetriesCount(3))

			res, err := rt.RoundTrip(tc.request)

			if tc.expectations.err != nil {
				assert.Error(t, err)
				assert.ErrorContains(t, err, tc.expectations.err.Error())
			} else {
				assert.Equal(t, tc.expectations.response, res)
			}
		})
	}
}
