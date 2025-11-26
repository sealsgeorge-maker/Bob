package router

import (
	"context"
	"encoding/json"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/network"
	"gitlab.com/gitlab-org/gitlab-runner/router/rpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

var (
	_ common.Network = (*Client)(nil)
)

const (
	requestIDMetadataKey = "x-request-id" // lowercase version of X-Request-ID
)

type Delegate interface {
	common.Network
	PrepareJobRequestForRequestJob(config common.RunnerConfig, sessionInfo *common.SessionInfo) common.JobRequest
	GetMetadata(ctx context.Context, config common.RunnerConfig) *common.Metadata
}

type Client struct {
	common.Network // delegate all the methods except RequestJob()
	delegate       Delegate

	factory *ClientConnFactory
}

func NewClient(delegate Delegate, certDirectory, userAgent string) *Client {
	return &Client{
		Network:  delegate,
		delegate: delegate,
		factory:  NewClientConnFactory(certDirectory, userAgent),
	}
}

func (c *Client) Shutdown() {
	c.factory.Shutdown()
}

func (c *Client) RequestJob(ctx context.Context, config common.RunnerConfig, sessionInfo *common.SessionInfo) (*common.JobResponse, bool) {
	client, glMeta := c.getClientOrNil(ctx, config)
	if client == nil {
		return c.delegate.RequestJob(ctx, config, sessionInfo)
	}

	jobRequest := c.delegate.PrepareJobRequestForRequestJob(config, sessionInfo)
	jobRequestJSON, err := json.Marshal(jobRequest)
	if err != nil {
		config.Log().WithError(err).Error("json.Marshal()")
		return nil, false
	}

	var responseMD metadata.MD
	requestCorrelationID := network.NewCorrelationID()
	job, err := client.GetJob(
		metadata.NewOutgoingContext(ctx, metadata.Pairs(
			requestIDMetadataKey, requestCorrelationID,
		)),
		&rpc.GetJobRequest{
			JobRequest: jobRequestJSON,
		},
		grpc.Header(&responseMD),
	)
	if err != nil {
		config.Log().WithError(err).Error("GetJob RPC")
		switch status.Code(err) {
		case codes.DeadlineExceeded, codes.Canceled, codes.Unavailable:
			return nil, true
		default:
			return nil, false
		}
	}
	if len(job.JobResponse) == 0 {
		return nil, true
	}
	var response common.JobResponse
	err = json.Unmarshal(job.JobResponse, &response)
	if err != nil {
		config.Log().WithError(err).Error("json.Unmarshal()")
		return nil, false
	}
	response.TLSData = glMeta.TLSData
	correlationIDs := responseMD[requestIDMetadataKey]
	if len(correlationIDs) == 0 {
		response.JobRequestCorrelationID = requestCorrelationID
	} else {
		response.JobRequestCorrelationID = correlationIDs[0]
	}
	return &response, true
}

func (c *Client) getClientOrNil(ctx context.Context, config common.RunnerConfig) (rpc.JobRouterClient, *common.Metadata) {
	glMeta := c.delegate.GetMetadata(ctx, config) // TODO cache
	if glMeta == nil {
		return nil, nil
	}
	if !glMeta.KAS.Enabled {
		return nil, glMeta
	}
	conn, err := c.factory.Dial(DialTarget{
		URL:         glMeta.KAS.ExternalURL,
		Token:       config.Token,
		TLSCAFile:   config.TLSCAFile, // use the same TLS bits as for the main GitLab URL
		TLSCertFile: config.TLSCertFile,
		TLSKeyFile:  config.TLSKeyFile,
	})
	if err != nil {
		config.Log().WithError(err).Error("Dial")
		return nil, glMeta
	}
	return rpc.NewJobRouterClient(conn), glMeta
}
