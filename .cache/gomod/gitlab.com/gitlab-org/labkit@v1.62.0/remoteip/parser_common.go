package remoteip

import (
	"errors"
	"net"
	"slices"
	"strings"
	"unicode"
)

var (
	ErrIPSpoofAttack = errors.New("ip spoofing attack detected")
)

// Default trusted proxies include local networks commonly used by proxies.
var defaultTrustedProxies = []string{
	"127.0.0.0/8",    // localhost IPv4 range, per RFC-3330
	"10.0.0.0/8",     // private IPv4 range 10.x.x.x
	"172.16.0.0/12",  // private IPv4 range 172.16.0.0 .. 172.31.255.255
	"192.168.0.0/16", // private IPv4 range 192.168.x.x
	"::1/128",        // localhost IPv6
	"fc00::/7",       // private IPv6 range fc00::/7
}

type commonRemoteIPParser struct {
	// TrustedProxies is a list of IP addresses or CIDR ranges that are considered trusted proxies
	TrustedProxies []string
	// CheckIPSpoofing enables the IP spoofing check between X-Forwarded-For and Client-IP headers
	CheckIPSpoofing bool

	keys struct {
		forwardedFor string
		clientIP     string
		realIP       string
	}
}

// newCommonRemoteIPParser creates a new CommonRemoteIPParser with the list of trusted proxies.
// If the list is empty, it will use the default trusted proxies.
func newCommonRemoteIPParser(trustedProxies []string) *commonRemoteIPParser {
	if len(trustedProxies) == 0 {
		trustedProxies = defaultTrustedProxies
	}

	return &commonRemoteIPParser{
		TrustedProxies:  trustedProxies,
		CheckIPSpoofing: true,
		keys: struct {
			forwardedFor string
			clientIP     string
			realIP       string
		}{
			forwardedFor: "X-Forwarded-For",
			clientIP:     "Client-IP",
			realIP:       "X-Real-IP",
		},
	}
}

// parseIP parses and validates a single IP address string.
func (p *commonRemoteIPParser) parseIP(addr string) string {
	// Trim whitespace
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return ""
	}

	// Try to use SplitHostPort to handle IP:port format
	host := addr
	h, _, err := net.SplitHostPort(addr)
	if err == nil {
		host = h
	} else if strings.HasPrefix(addr, "[") && strings.HasSuffix(addr, "]") {
		// Could be IPv6 with brackets but no port: "[IPv6]"
		host = addr[1 : len(addr)-1]
	}

	// Parse the IP address
	ip := net.ParseIP(host)
	if ip == nil {
		return ""
	}

	// Check if it has a netmask by looking for slash
	if strings.Contains(addr, "/") {
		return "" // Reject CIDR notation
	}

	return ip.String()
}

// parseIPsFromHeader extracts a list of IPs from a header value.
// This is the same as the HTTP version.
func (p *commonRemoteIPParser) parseIPsFromHeader(header string) []string {
	if header == "" {
		return []string{}
	}

	// Trim the header and split by commas or whitespace
	parts := strings.FieldsFunc(strings.TrimSpace(header), func(r rune) bool {
		return r == ',' || unicode.IsSpace(r)
	})

	ips := make([]string, 0, len(parts))
	for _, part := range parts {
		// Try to parse the IP (this also handles cleaning)
		if ip := p.parseIP(part); ip != "" {
			ips = append(ips, ip)
		}
	}

	return ips
}

// filterProxies removes trusted proxy IPs from the list.
func (p *commonRemoteIPParser) filterProxies(ips []string) []string {
	if len(ips) == 0 {
		return ips
	}

	filtered := make([]string, 0, len(ips))

	for _, ip := range ips {
		if !p.isTrustedProxy(ip) {
			filtered = append(filtered, ip)
		}
	}

	return filtered
}

// isTrustedProxy checks if an IP is in the trusted proxies list.
func (p *commonRemoteIPParser) isTrustedProxy(ip string) bool {
	if ip == "" {
		return false
	}

	parsedIP := net.ParseIP(ip)
	if parsedIP == nil {
		return false
	}

	for _, trustedProxy := range p.TrustedProxies {
		// Handle both CIDR ranges and specific IPs
		if strings.Contains(trustedProxy, "/") {
			_, ipNet, err := net.ParseCIDR(trustedProxy)
			if err == nil && ipNet.Contains(parsedIP) {
				return true
			}
		} else if trustedProxy == ip {
			return true
		}
	}

	return false
}

// calculateIP is the common logic for determining the client's IP address
// based on the provided IP lists from headers/metadata.
func (p *commonRemoteIPParser) calculateIP(forwardedIPs, clientIPs, realIPs []string, remoteAddr string) (string, error) {
	// Check for potential IP spoofing if both forwarded and client headers are present
	if p.CheckIPSpoofing && len(clientIPs) > 0 && len(forwardedIPs) > 0 {
		// If the last client IP is not in the forwarded IPs list, it might be spoofing
		lastClientIP := clientIPs[len(clientIPs)-1]
		if !slices.Contains(forwardedIPs, lastClientIP) {
			return "", ErrIPSpoofAttack
		}
	}

	// Combine IPs from metadata (in original order)
	ips := make([]string, 0, len(forwardedIPs)+len(realIPs)+len(clientIPs))
	ips = append(ips, forwardedIPs...)
	ips = append(ips, realIPs...)
	ips = append(ips, clientIPs...)

	// Filter out trusted proxies
	filteredIPs := p.filterProxies(append(ips, remoteAddr))
	if len(filteredIPs) > 0 {
		return filteredIPs[0], nil
	}

	// If all IPs are trusted proxies, return the "furthest away" IP
	// (which is the last IP in the list after filtering)
	if len(ips) > 0 {
		return ips[len(ips)-1], nil
	}

	// Final fallback is the remote address
	return remoteAddr, nil
}
