package remoteip

import (
	"context"
	"errors"
	"strings"

	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
)

var (
	ErrNoPeerInfo = errors.New("no peer information in context")
)

// GRPCRemoteIPParser extracts and validates the client's true IP address from gRPC metadata.
// This is adapted from the HTTP RemoteIPParser to work with gRPC contexts and metadata.
type GRPCRemoteIPParser struct {
	commonRemoteIPParser
}

// NewGRPCRemoteIPParser creates a new GRPCRemoteIPParser with the list of trusted proxies.
// If the list is empty, it will use the default trusted proxies.
func NewGRPCRemoteIPParser(trustedProxies []string) *GRPCRemoteIPParser {
	return &GRPCRemoteIPParser{
		commonRemoteIPParser: *newCommonRemoteIPParser(trustedProxies),
	}
}

// GetIP extracts the client's true IP address from the gRPC context
// following a similar approach to the HTTP version's calculate_ip method.
func (p *GRPCRemoteIPParser) GetIP(ctx context.Context) (string, error) {
	// Get the direct remote address from peer info
	remoteAddr, err := p.getPeerAddress(ctx)
	if err != nil {
		return "", err
	}

	// Get metadata from context
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		// If there's no metadata, just return the peer address
		return remoteAddr, nil
	}

	// Get IPs from X-Forwarded-For metadata
	forwardedIPs := p.parseIPsFromMetadata(md, p.keys.forwardedFor)

	// Get IPs from Client-IP metadata
	clientIPs := p.parseIPsFromMetadata(md, p.keys.clientIP)

	// Also check for X-Real-IP which is common in some proxy setups
	realIPs := p.parseIPsFromMetadata(md, p.keys.realIP)

	return p.calculateIP(forwardedIPs, clientIPs, realIPs, remoteAddr)
}

// getPeerAddress extracts the remote address from the peer info in the context.
func (p *GRPCRemoteIPParser) getPeerAddress(ctx context.Context) (string, error) {
	peerInfo, ok := peer.FromContext(ctx)
	if !ok || peerInfo.Addr == nil {
		return "", ErrNoPeerInfo
	}

	// Extract IP from the peer address
	addr := peerInfo.Addr.String()
	return p.parseIP(addr), nil
}

// parseIPsFromMetadata extracts a list of IPs from metadata values for a given key.
func (p *GRPCRemoteIPParser) parseIPsFromMetadata(md metadata.MD, key string) []string {
	// gRPC metadata keys are in lower case format
	values := md.Get(strings.ToLower(key))
	if len(values) == 0 {
		return []string{}
	}

	var allIPs []string
	for _, value := range values {
		// Each value might contain multiple IPs separated by commas
		ips := p.parseIPsFromHeader(value)
		allIPs = append(allIPs, ips...)
	}

	return allIPs
}
