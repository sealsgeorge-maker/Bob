package docker

import (
	"context"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"time"

	"github.com/moby/moby/client"
)

const (
	defaultTimeout               = 300 * time.Second
	defaultKeepAlive             = 10 * time.Second
	defaultTLSHandshakeTimeout   = 60 * time.Second
	defaultResponseHeaderTimeout = 120 * time.Second
	defaultExpectContinueTimeout = 120 * time.Second
	defaultIdleConnTimeout       = 10 * time.Second
)

var (
	useTestDialerFunc = false
	errDialerTest     = errors.New("custom dialer error")
	testDialerFunc    = func(context.Context, string, string) (net.Conn, error) {
		return nil, errDialerTest
	}
)

func WithCustomTLSClientConfig(c Credentials) client.Opt {
	var cacertPath, certPath, keyPath string
	if c.CertPath != "" {
		cacertPath = filepath.Join(c.CertPath, "ca.pem")
		certPath = filepath.Join(c.CertPath, "cert.pem")
		keyPath = filepath.Join(c.CertPath, "key.pem")
	}

	if c.TLSVerify {
		return client.WithTLSClientConfig(cacertPath, certPath, keyPath)
	}

	// Return a no-op option that doesn't modify the client
	// We can't create our own function literal here because clientConfig is unexported
	return client.WithHTTPHeaders(nil)
}

func WithCustomHTTPClient(transport *http.Transport, hostURL string) client.Opt {
	// In Docker v29, WithHTTPClient replaces the entire transport including the Unix socket dialer
	// For Unix sockets, we should NOT override the HTTP client to avoid breaking socket connections
	// Instead, return a no-op and let Docker handle Unix sockets internally
	if url, err := client.ParseHostURL(hostURL); err == nil {
		if url.Scheme == "unix" {
			// For Unix sockets, don't override the HTTP client
			// Just return a no-op option
			return client.WithHTTPHeaders(nil)
		}
	}

	// For non-Unix schemes (tcp, http, https), set up custom transport
	transport.TLSHandshakeTimeout = defaultTLSHandshakeTimeout
	transport.ResponseHeaderTimeout = defaultResponseHeaderTimeout
	transport.ExpectContinueTimeout = defaultExpectContinueTimeout
	transport.IdleConnTimeout = defaultIdleConnTimeout

	// Set up the dialer for network connections
	dialer := &net.Dialer{
		Timeout:   defaultTimeout,
		KeepAlive: defaultKeepAlive,
	}

	if !useTestDialerFunc {
		transport.DialContext = dialer.DialContext
	} else {
		transport.DialContext = testDialerFunc
	}

	// Set up the HTTP client with custom CheckRedirect
	httpClient := &http.Client{
		Transport: transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return ErrRedirectNotAllowed
		},
	}

<<<<<<< Updated upstream
=======
	// For network schemes (tcp, http, https), set additional timeouts and custom dialer
	switch url.Scheme {
	case "tcp", "http", "https": //nolint:goconst
		transport.TLSHandshakeTimeout = defaultTLSHandshakeTimeout
		transport.ResponseHeaderTimeout = defaultResponseHeaderTimeout
		transport.ExpectContinueTimeout = defaultExpectContinueTimeout
		transport.IdleConnTimeout = defaultIdleConnTimeout

		dialer := &net.Dialer{
			Timeout:   defaultTimeout,
			KeepAlive: defaultKeepAlive,
		}

		if !useTestDialerFunc {
			transport.DialContext = dialer.DialContext
		} else {
			transport.DialContext = testDialerFunc
		}
	}

>>>>>>> Stashed changes
	// Return the WithHTTPClient option
	return client.WithHTTPClient(httpClient)
}
