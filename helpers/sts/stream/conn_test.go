//go:build !integration

package stream

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConnection(t *testing.T) {
	const (
		testRequestURI = "/test/request"
	)

	rcvOut, rcvIn := io.Pipe()
	sndOut, sndIn := io.Pipe()

	receivedRequest := make(chan struct{})
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		t.Log("method", r.Method, "requestURI", r.RequestURI)
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, testRequestURI, r.RequestURI)

		rw.WriteHeader(http.StatusTeapot)
		close(receivedRequest)
	}))
	server.Listener = NewListener(rcvOut, sndIn)

	transport, ok := http.DefaultTransport.(*http.Transport)
	require.Truef(t, ok, "casting transport to *http.Transport, got %T", http.DefaultTransport)

	firstConnectionDialed := make(chan struct{})
	markFirstConnectionDialed := sync.OnceFunc(func() {
		close(firstConnectionDialed)
	})

	dialer := NewDialer(sndOut, rcvIn)
	transport.DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) {
		conn, err := dialer.DialContext(ctx, addr)
		markFirstConnectionDialed()

		return conn, err
	}

	client := &http.Client{
		Transport: transport,
	}

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://fake-host"+testRequestURI, nil)
	require.NoError(t, err)

	go func() {
		i := 0
		for {
			i++
			select {
			case <-t.Context().Done():
				return
			case <-time.After(10 * time.Millisecond):
				resp, err := client.Do(req)
				assert.NoError(t, err)
				if assert.NotNil(t, resp) {
					assert.Equal(t, http.StatusTeapot, resp.StatusCode)
				}
			}
		}
	}()

	t.Log("starting sleep")
	<-firstConnectionDialed
	<-time.After(250 * time.Millisecond)
	t.Log("finished sleep")

	server.Start()
	defer server.Close()

	select {
	case <-time.After(5 * time.Second):
		assert.Fail(t, "timed out waiting for test request")
	case <-receivedRequest:
		t.Log("received request")
	}
}
