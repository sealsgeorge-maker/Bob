package remoteip

import (
	"context"
	"net"
	"testing"

	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
)

func TestGRPCRemoteIPParser_GetIP(t *testing.T) {
	tests := []struct {
		name            string
		trustedProxies  []string
		metadata        map[string]string
		peerAddr        string
		disableSpoofing bool // Changed to disableSpoofing - false by default means spoofing check is enabled
		expectedIP      string
		expectedError   error
	}{
		{
			name:           "Direct connection without proxy",
			trustedProxies: nil,
			peerAddr:       "203.0.113.1:12345",
			expectedIP:     "203.0.113.1",
			expectedError:  nil,
		},
		{
			name:           "Single proxy with X-Forwarded-For",
			trustedProxies: []string{"10.0.0.0/8"},
			metadata: map[string]string{
				"x-forwarded-for": "203.0.113.1",
			},
			peerAddr:      "10.0.0.1:12345",
			expectedIP:    "203.0.113.1",
			expectedError: nil,
		},
		{
			name:           "Only CIDR notation in header falls back to peer",
			trustedProxies: []string{"10.0.0.0/8"},
			metadata: map[string]string{
				"x-forwarded-for": "203.0.113.0/24",
			},
			peerAddr:      "10.0.0.1:12345",
			expectedIP:    "10.0.0.1",
			expectedError: nil,
		},
		{
			name:           "Multiple proxies in X-Forwarded-For",
			trustedProxies: []string{"10.0.0.0/8", "192.168.0.0/16"},
			metadata: map[string]string{
				"x-forwarded-for": "203.0.113.1, 10.0.0.2, 192.168.1.1",
			},
			peerAddr:      "10.0.0.1:12345",
			expectedIP:    "203.0.113.1",
			expectedError: nil,
		},
		{
			name:           "All trusted proxies - return furthest",
			trustedProxies: []string{"10.0.0.0/8", "192.168.0.0/16", "203.0.113.0/24"},
			metadata: map[string]string{
				"x-forwarded-for": "203.0.113.1, 10.0.0.2",
			},
			peerAddr:      "192.168.1.1:12345",
			expectedIP:    "10.0.0.2",
			expectedError: nil,
		},
		{
			name:           "IP spoofing detected",
			trustedProxies: []string{"10.0.0.0/8"},
			metadata: map[string]string{
				"x-forwarded-for": "203.0.113.1",
				"client-ip":       "198.51.100.1",
			},
			peerAddr:      "10.0.0.1:12345",
			expectedError: ErrIPSpoofAttack,
		},
		{
			name:           "IP spoofing check disabled",
			trustedProxies: []string{"10.0.0.0/8"},
			metadata: map[string]string{
				"x-forwarded-for": "203.0.113.1",
				"client-ip":       "198.51.100.1",
			},
			peerAddr:        "10.0.0.1:12345",
			disableSpoofing: true,
			expectedIP:      "203.0.113.1",
			expectedError:   nil,
		},
		{
			name:           "X-Real-IP header",
			trustedProxies: []string{"10.0.0.0/8"},
			metadata: map[string]string{
				"x-real-ip": "203.0.113.5",
			},
			peerAddr:      "10.0.0.1:12345",
			expectedIP:    "203.0.113.5",
			expectedError: nil,
		},
		{
			name:           "IPv6 address",
			trustedProxies: []string{"::1/128"},
			metadata: map[string]string{
				"x-forwarded-for": "2001:db8::1",
			},
			peerAddr:      "[::1]:12345",
			expectedIP:    "2001:db8::1",
			expectedError: nil,
		},
		{
			name:           "IPv6 with brackets",
			trustedProxies: nil,
			peerAddr:       "[2001:db8::1]:12345",
			expectedIP:     "2001:db8::1",
			expectedError:  nil,
		},
		{
			name:           "Multiple values in same header",
			trustedProxies: []string{"10.0.0.0/8"},
			metadata: map[string]string{
				"x-forwarded-for": "203.0.113.1, 203.0.113.2, 10.0.0.2",
			},
			peerAddr:      "10.0.0.1:12345",
			expectedIP:    "203.0.113.1",
			expectedError: nil,
		},
		{
			name:          "No peer info",
			expectedError: ErrNoPeerInfo,
		},
		{
			name:           "Invalid IPs are filtered out",
			trustedProxies: []string{"10.0.0.0/8"},
			metadata: map[string]string{
				"x-forwarded-for": "invalid, 203.0.113.1, not-an-ip",
			},
			peerAddr:      "10.0.0.1:12345",
			expectedIP:    "203.0.113.1",
			expectedError: nil,
		},
		{
			name:           "CIDR notation in header is rejected",
			trustedProxies: []string{"10.0.0.0/8"},
			metadata: map[string]string{
				"x-forwarded-for": "203.0.113.0/24, 203.0.113.1",
			},
			peerAddr:      "10.0.0.1:12345",
			expectedIP:    "203.0.113.1",
			expectedError: nil,
		},
		{
			name:           "Direct connection from trusted proxy without headers",
			trustedProxies: []string{"192.168.1.1"},
			peerAddr:       "192.168.1.1:12345",
			expectedIP:     "192.168.1.1",
			expectedError:  nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parser := NewGRPCRemoteIPParser(tt.trustedProxies)
			if tt.disableSpoofing {
				parser.CheckIPSpoofing = false
			}

			ctx := context.Background()

			// Add metadata if provided
			if len(tt.metadata) > 0 {
				md := metadata.New(tt.metadata)
				ctx = metadata.NewIncomingContext(ctx, md)
			}

			// Add peer info if provided
			if tt.peerAddr != "" {
				addr, err := net.ResolveTCPAddr("tcp", tt.peerAddr)
				if err != nil {
					t.Fatalf("Failed to parse peer address: %v", err)
				}
				p := &peer.Peer{Addr: addr}
				ctx = peer.NewContext(ctx, p)
			}

			ip, err := parser.GetIP(ctx)

			// Check error
			if tt.expectedError != nil {
				if err == nil || err.Error() != tt.expectedError.Error() {
					t.Errorf("Expected error %v, got %v", tt.expectedError, err)
				}
				return
			}

			if err != nil {
				t.Errorf("Unexpected error: %v", err)
				return
			}

			// Check IP
			if ip != tt.expectedIP {
				t.Errorf("Expected IP %s, got %s", tt.expectedIP, ip)
			}
		})
	}
}

func TestGRPCParseIP(t *testing.T) {
	parser := GRPCRemoteIPParser{}
	tests := []struct {
		name     string
		addr     string
		expected string
	}{
		{
			name:     "Empty string",
			addr:     "",
			expected: "",
		},
		{
			name:     "Whitespace string",
			addr:     "  ",
			expected: "",
		},
		{
			name:     "Valid IPv4",
			addr:     "192.168.1.1",
			expected: "192.168.1.1",
		},
		{
			name:     "Valid IPv4 with port",
			addr:     "192.168.1.1:8080",
			expected: "192.168.1.1",
		},
		{
			name:     "Valid IPv6",
			addr:     "2001:db8::1",
			expected: "2001:db8::1",
		},
		{
			name:     "Valid IPv6 with brackets",
			addr:     "[2001:db8::1]",
			expected: "2001:db8::1",
		},
		{
			name:     "Valid IPv6 with port",
			addr:     "[2001:db8::1]:8080",
			expected: "2001:db8::1",
		},
		{
			name:     "Valid IPv6 localhost with brackets",
			addr:     "[::1]",
			expected: "::1",
		},
		{
			name:     "Invalid IP",
			addr:     "not-an-ip",
			expected: "",
		},
		{
			name:     "CIDR notation",
			addr:     "192.168.1.0/24",
			expected: "",
		},
		{
			name:     "IPv6 CIDR notation",
			addr:     "2001:db8::/32",
			expected: "",
		},
		{
			name:     "IP with slash not in CIDR",
			addr:     "192.168.1.1/not-cidr",
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ip := parser.parseIP(tt.addr)
			if ip != tt.expected {
				t.Errorf("Expected IP '%s', got '%s'", tt.expected, ip)
			}
		})
	}
}

func TestParseIPsFromHeader(t *testing.T) {
	parser := GRPCRemoteIPParser{}
	tests := []struct {
		name     string
		header   string
		expected []string
	}{
		{
			name:     "Empty header",
			header:   "",
			expected: []string{},
		},
		{
			name:     "Single IP",
			header:   "192.168.1.1",
			expected: []string{"192.168.1.1"},
		},
		{
			name:     "Multiple IPs comma separated",
			header:   "203.0.113.1, 10.0.0.2",
			expected: []string{"203.0.113.1", "10.0.0.2"},
		},
		{
			name:     "Multiple IPs space separated",
			header:   "203.0.113.1 10.0.0.2",
			expected: []string{"203.0.113.1", "10.0.0.2"},
		},
		{
			name:     "Multiple IPs with extra spaces",
			header:   "  203.0.113.1 ,  10.0.0.2  ",
			expected: []string{"203.0.113.1", "10.0.0.2"},
		},
		{
			name:     "Invalid and valid IPs",
			header:   "invalid, 203.0.113.1, not-an-ip",
			expected: []string{"203.0.113.1"},
		},
		{
			name:     "IPv6 address",
			header:   "2001:db8::1",
			expected: []string{"2001:db8::1"},
		},
		{
			name:     "IPv6 with port",
			header:   "[2001:db8::1]:12345",
			expected: []string{"2001:db8::1"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ips := parser.parseIPsFromHeader(tt.header)
			if len(ips) != len(tt.expected) {
				t.Fatalf("Expected %d IPs, got %d. Got: %v, Expected: %v", len(tt.expected), len(ips), ips, tt.expected)
			}
			for i, ip := range ips {
				if ip != tt.expected[i] {
					t.Errorf("Expected IP %s at index %d, got %s", tt.expected[i], i, ip)
				}
			}
		})
	}
}

func TestGRPCFilterProxies(t *testing.T) {
	parser := NewGRPCRemoteIPParser([]string{"10.0.0.0/8", "192.168.1.1", "2001:db8::/32"})
	tests := []struct {
		name     string
		ips      []string
		expected []string
	}{
		{
			name:     "Empty IP list",
			ips:      []string{},
			expected: []string{},
		},
		{
			name:     "Nil IP list",
			ips:      nil,
			expected: nil,
		},
		{
			name:     "No proxies",
			ips:      []string{"1.2.3.4", "5.6.7.8"},
			expected: []string{"1.2.3.4", "5.6.7.8"},
		},
		{
			name:     "Some proxies",
			ips:      []string{"1.2.3.4", "10.0.0.1", "192.168.1.1", "5.6.7.8"},
			expected: []string{"1.2.3.4", "5.6.7.8"},
		},
		{
			name:     "All proxies",
			ips:      []string{"10.0.0.1", "192.168.1.1", "2001:db8::1"},
			expected: []string{},
		},
		{
			name:     "Mixed IPv4 and IPv6",
			ips:      []string{"2001:db8::1", "1.2.3.4", "10.0.0.1"},
			expected: []string{"1.2.3.4"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			filtered := parser.filterProxies(tt.ips)
			if len(filtered) != len(tt.expected) {
				t.Fatalf("Expected %d IPs, got %d. Got: %v, Expected: %v", len(tt.expected), len(filtered), filtered, tt.expected)
			}
			for i, ip := range filtered {
				if ip != tt.expected[i] {
					t.Errorf("Expected IP %s at index %d, got %s", tt.expected[i], i, ip)
				}
			}
		})
	}
}

func TestGRPCRemoteIPParser_CustomMetadataKeys(t *testing.T) {
	parser := NewGRPCRemoteIPParser([]string{"10.0.0.0/8"})

	// Customize metadata keys
	parser.keys.forwardedFor = "custom-forwarded"
	parser.keys.clientIP = "custom-client"
	parser.keys.realIP = "custom-real"

	md := metadata.New(map[string]string{
		"custom-forwarded": "203.0.113.1",
		"x-forwarded-for":  "198.51.100.1", // Should be ignored
	})
	ctx := metadata.NewIncomingContext(context.Background(), md)

	// Add peer info
	addr, _ := net.ResolveTCPAddr("tcp", "10.0.0.1:12345")
	p := &peer.Peer{Addr: addr}
	ctx = peer.NewContext(ctx, p)

	ip, err := parser.GetIP(ctx)
	if err != nil {
		t.Errorf("Unexpected error: %v", err)
	}

	if ip != "203.0.113.1" {
		t.Errorf("Expected IP 203.0.113.1, got %s", ip)
	}
}

func TestGRPCRemoteIPParser_MultipleMetadataValues(t *testing.T) {
	parser := NewGRPCRemoteIPParser([]string{"10.0.0.0/8"})

	// gRPC metadata can have multiple values for the same key
	md := metadata.MD{
		"x-forwarded-for": []string{"203.0.113.1", "203.0.113.2"},
	}
	ctx := metadata.NewIncomingContext(context.Background(), md)

	// Add peer info
	addr, _ := net.ResolveTCPAddr("tcp", "10.0.0.1:12345")
	p := &peer.Peer{Addr: addr}
	ctx = peer.NewContext(ctx, p)

	ip, err := parser.GetIP(ctx)
	if err != nil {
		t.Errorf("Unexpected error: %v", err)
	}

	// Should get the first non-proxy IP
	if ip != "203.0.113.1" {
		t.Errorf("Expected IP 203.0.113.1, got %s", ip)
	}
}

func BenchmarkGRPCRemoteIPParser_GetIP(b *testing.B) {
	parser := NewGRPCRemoteIPParser([]string{"10.0.0.0/8", "192.168.0.0/16"})

	md := metadata.New(map[string]string{
		"x-forwarded-for": "203.0.113.1, 10.0.0.2, 192.168.1.1",
		"client-ip":       "203.0.113.1",
	})
	ctx := metadata.NewIncomingContext(context.Background(), md)

	addr, _ := net.ResolveTCPAddr("tcp", "10.0.0.1:12345")
	p := &peer.Peer{Addr: addr}
	ctx = peer.NewContext(ctx, p)

	b.ResetTimer()
	for range b.N {
		_, _ = parser.GetIP(ctx)
	}
}

func TestGRPCIsTrustedProxy(t *testing.T) {
	parser := NewGRPCRemoteIPParser([]string{"10.0.0.0/8", "192.168.1.1", "2001:db8::/32", "::1", "203.0.113.10"})
	tests := []struct {
		name     string
		ip       string
		expected bool
	}{
		{
			name:     "Empty IP",
			ip:       "",
			expected: false,
		},
		{
			name:     "Invalid IP",
			ip:       "not-an-ip",
			expected: false,
		},
		{
			name:     "Trusted IP in CIDR",
			ip:       "10.1.2.3",
			expected: true,
		},
		{
			name:     "Trusted IP exact match",
			ip:       "192.168.1.1",
			expected: true,
		},
		{
			name:     "Untrusted IP",
			ip:       "1.2.3.4",
			expected: false,
		},
		{
			name:     "Trusted IPv6 in CIDR",
			ip:       "2001:db8:dead:beef::1",
			expected: true,
		},
		{
			name:     "Trusted IPv6 exact match",
			ip:       "::1",
			expected: true,
		},
		{
			name:     "Untrusted IPv6",
			ip:       "2002:db8::1",
			expected: false,
		},
		{
			name:     "Trusted public IP exact match",
			ip:       "203.0.113.10",
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isTrusted := parser.isTrustedProxy(tt.ip)
			if isTrusted != tt.expected {
				t.Errorf("Expected isTrustedProxy(%s) to be %v, but got %v", tt.ip, tt.expected, isTrusted)
			}
		})
	}
}
