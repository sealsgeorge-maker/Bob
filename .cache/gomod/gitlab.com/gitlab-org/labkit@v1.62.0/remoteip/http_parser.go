package remoteip

import (
	"net/http"
)

// HTTPRemoteIPParser extracts and validates the client's true IP address from HTTP request headers.
// This is a port of the Rails code:
// https://github.com/rails/rails/blob/v8.0.2/actionpack/lib/action_dispatch/middleware/remote_ip.rb#L109-L167
type HTTPRemoteIPParser struct {
	commonRemoteIPParser
}

// RemoteIPParser extracts and validates the client's true IP address from HTTP request headers.
//
// Deprecated: This struct added to maintain backwards compatibility and will be removed later. Use HTTPRemoteIPParser instead.
type RemoteIPParser struct {
	HTTPRemoteIPParser
}

// NewRemoteIPParser creates a new RemoteIPParser with the list of trusted proxies.
// If the list is empty, it will use the default trusted proxies.
//
// Deprecated: This method added to maintain backwards compatibility and will be removed later. Use HTTPRemoteIPParser instead.
func NewRemoteIPParser(trustedProxies []string) *RemoteIPParser {
	if len(trustedProxies) == 0 {
		trustedProxies = defaultTrustedProxies
	}
	return &RemoteIPParser{
		HTTPRemoteIPParser: *NewHTTPRemoteIPParser(trustedProxies),
	}
}

// NewRemoteIPParser creates a new RemoteIPParser with the list of trusted proxies.
// If the list is empty, it will use the default trusted proxies.
func NewHTTPRemoteIPParser(trustedProxies []string) *HTTPRemoteIPParser {
	return &HTTPRemoteIPParser{
		commonRemoteIPParser: *newCommonRemoteIPParser(trustedProxies),
	}
}

// GetIP extracts the client's true IP address from the request
// following a similar approach to Rails' calculate_ip method.
func (p *HTTPRemoteIPParser) GetIP(r *http.Request) (string, error) {
	// Get the direct remote address (equivalent to REMOTE_ADDR in Rails)
	remoteAddr := p.parseIP(r.RemoteAddr)

	// Get IPs from X-Forwarded-For header(s)
	// In Go, r.Header.Get() returns joined values if there are multiple headers with the same name
	forwardedIPs := p.parseIPsFromHeader(r.Header.Get(p.keys.forwardedFor))

	// Get IPs from Client-IP header(s)
	clientIPs := p.parseIPsFromHeader(r.Header.Get(p.keys.clientIP))

	// Get IPs from X-Real-IP header(s)
	realIPs := p.parseIPsFromHeader(r.Header.Get(p.keys.realIP))

	return p.calculateIP(forwardedIPs, clientIPs, realIPs, remoteAddr)
}
