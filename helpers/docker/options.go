package docker

import (
	"context"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"time"

	"github.com/docker/go-connections/sockets"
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
	url, err := client.ParseHostURL(hostURL)
	if err != nil {
		// Return a no-op if we can't parse the URL - let other validation catch it
		return client.WithHTTPHeaders(nil)
	}

	// Use sockets.ConfigureTransport to properly set up Unix/npipe dialers
	// This sets DisableCompression for unix/npipe and configures the appropriate dialer
	if err := sockets.ConfigureTransport(transport, url.Scheme, url.Host); err != nil {
		// If ConfigureTransport fails, continue anyway - it only fails for unsupported schemes
		// which will be caught later
		// Return a no-op if we can't parse the URL - let other validation catch it
		return client.WithHTTPHeaders(nil)
	}

	// Set up the HTTP client with custom CheckRedirect
	httpClient := &http.Client{
		Transport: transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return ErrRedirectNotAllowed
		},
	}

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

	// Return the WithHTTPClient option
	return client.WithHTTPClient(httpClient)
}
