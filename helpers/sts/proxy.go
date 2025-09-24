package sts

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/sirupsen/logrus"
)

type ProxyEndpoint struct {
	Network string
	Port    int
}

func NewProxyEndpoint(port int) ProxyEndpoint {
	return ProxyEndpoint{Network: "tcp", Port: port}
}

func (ep ProxyEndpoint) String() string {
	return fmt.Sprintf("%s/%d", ep.Network, ep.Port)
}

func (ep ProxyEndpoint) Address() string {
	return fmt.Sprintf("0.0.0.0:%d", ep.Port)
}

type Proxy struct {
	log logrus.FieldLogger

	server *Server
	client *Client

	grpcConnectionTimeout time.Duration
	pe                    ProxyEndpoint
}

func NewProxy(log logrus.FieldLogger, d dialer, grpcConnectionTimeout time.Duration, pe ProxyEndpoint) (*Proxy, error) {
	c, err := NewClient(log, d)
	if err != nil {
		return nil, fmt.Errorf("could not create client: %w", err)
	}

	p := &Proxy{
		log:                   log,
		server:                NewServer(log, c),
		client:                c,
		grpcConnectionTimeout: grpcConnectionTimeout,
		pe:                    pe,
	}

	return p, nil
}

func (p *Proxy) Run(ctx context.Context) error {
	p.log.WithField("address", p.pe).Info("Opening listener")
	l, err := net.Listen(p.pe.Network, p.pe.Address())
	if err != nil {
		return fmt.Errorf("opening listener: %w", err)
	}

	errCh := make(chan error)

	go func() {
		p.log.Info("Starting STS proxy gRPC server")
		errCh <- p.server.ListenBlocking(l)
	}()

	p.log.Info("Connecting STS proxy gRPC client to STS gRPC Server in runner")
	err = p.client.ConnectWithTimeout(ctx, p.grpcConnectionTimeout)
	if err != nil {
		return fmt.Errorf("connecting to runner STS gRPC Server: %w", err)
	}

	p.log.Info("STS proxy gRPC client connected")

	select {
	case err := <-errCh:
		p.log.WithError(err).Error("STS proxy gRPC server exited")
	case <-ctx.Done():
		p.log.Info("Received stop signal")
	}

	err = p.Stop()
	if err != nil {
		return fmt.Errorf("stopping gRPC proxy: %w", err)
	}

	return nil
}

func (p *Proxy) Stop() error {
	p.log.Info("Stopping STS proxy gRPC server")
	p.server.Stop()

	p.log.Info("Closing STS Proxy gRPC client")
	err := p.client.Close()
	if err != nil {
		return fmt.Errorf("closing STS proxy gRPC client: %w", err)
	}

	return nil
}
