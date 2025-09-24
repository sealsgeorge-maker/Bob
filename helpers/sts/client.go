package sts

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/sirupsen/logrus"
	"google.golang.org/grpc"
	"google.golang.org/grpc/connectivity"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	proto2 "gitlab.com/gitlab-org/gitlab-runner/helpers/sts/proto"
)

const (
	DefaultConnectTimeout = 5 * time.Second
)

type dialer interface {
	DialContext(_ context.Context, addr string) (net.Conn, error)
}

type Client struct {
	log logrus.FieldLogger

	grpcClient proto2.STSClient
	grpcConn   *grpc.ClientConn
}

func NewClient(logger logrus.FieldLogger, d dialer) (*Client, error) {
	opts := []grpc.DialOption{
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) {
			logger.WithField("addr", addr).Debug("dialing gRPC client")
			conn, err := d.DialContext(ctx, addr)
			if err != nil {
				logger.WithError(err).Error("failed to dial gRPC client")
				return nil, err
			}

			logger.Debug("gRPC client successfully dialed")

			return conn, nil
		}),
	}

	conn, err := grpc.NewClient("localhost:1", opts...)
	if err != nil {
		return nil, fmt.Errorf("creating gRPC client: %w", err)
	}

	c := &Client{
		log:        logger,
		grpcClient: proto2.NewSTSClient(conn),
		grpcConn:   conn,
	}

	return c, nil
}

func (c *Client) Connect(ctx context.Context) error {
	return c.ConnectWithTimeout(ctx, DefaultConnectTimeout)
}

func (c *Client) ConnectWithTimeout(ctx context.Context, timeout time.Duration) error {
	c.log.Debug("Connecting to gRPC server")

	c.grpcConn.Connect()

	err := RetryWithBackoff(ctx, timeout, func() error {
		state := c.grpcConn.GetState()
		if state != connectivity.Ready {
			return fmt.Errorf("gRPC connection is not ready: %s", state)
		}

		return nil
	})

	if err != nil {
		c.log.WithError(err).Warn("gRPC connection failure", "error")

		return err
	}

	c.log.Debug("gRPC connection succeeded")

	return nil
}

func (c *Client) Close() error {
	return c.grpcConn.Close()
}

func (c *Client) Sign(ctx context.Context, data []byte) ([]byte, error) {
	req := &proto2.SignRequest{
		Data: data,
	}

	resp, err := c.grpcClient.Sign(ctx, req)
	if err != nil {
		code := status.Code(err)
		c.log.WithField("grpc_code", code).WithError(err).Error("failed to sign data")

		return nil, err
	}

	return resp.SignedData, nil
}
