package router

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/circuitbreaker"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
	"gitlab.com/gitlab-org/gitlab-runner/network"
	"gitlab.com/gitlab-org/gitlab-runner/router/rpc"
)

var (
	_ common.Network       = (*Client)(nil)
	_ prometheus.Collector = (*Client)(nil)
)

const (
	requestIDMetadataKey = "x-request-id" // lowercase version of X-Request-ID
	discoveryTTL         = time.Hour

	// routerBreakerFailureThreshold is the number of consecutive Relay failures
	// that trips the breaker. Below it, failures are treated as transient and
	// the runner keeps polling Relay.
	routerBreakerFailureThreshold = 3
	// routerBreakerOpenTimeout is how long the breaker stays open before
	// allowing a single trial request to check whether Relay has recovered.
	routerBreakerOpenTimeout = 30 * time.Second
)

// isRelayFailure reports whether a GetJob gRPC status code indicates Relay is
// unreachable and should count toward tripping the circuit breaker. It is
// scoped to availability/transport failures, which the non-router path treats
// as healthy ("keep polling").
//
// Server-side and request-level errors (Internal, Unknown, ResourceExhausted,
// InvalidArgument, etc.) are not breaker failures: they fall through to the
// default handling, which marks the runner unhealthy. Unimplemented is the
// deliberate-disable path and is handled separately.
func isRelayFailure(code codes.Code) bool {
	switch code {
	case codes.Unavailable, codes.DeadlineExceeded, codes.Canceled:
		return true
	default:
		return false
	}
}

type Delegate interface {
	common.Network
	PrepareJobRequest(config common.RunnerConfig, sessionInfo *common.SessionInfo) common.JobRequest
	GetRouterDiscovery(ctx context.Context, config common.RunnerConfig) *common.RouterDiscovery
}

type Client struct {
	common.Network   // delegate all the methods except RequestJob()
	delegate         Delegate
	factory          *ClientConnFactory
	breaker          *circuitbreaker.Breaker
	breakerState     prometheus.Gauge
	breakerTrips     prometheus.Counter
	breakerFallbacks prometheus.Counter
	discoveryCache   *prometheus.CounterVec
	getJobDuration   *prometheus.HistogramVec
	mu               sync.Mutex
	disco            *common.RouterDiscovery
	discoExpiresAt   time.Time
}

func NewClient(delegate Delegate, certDirectory, userAgent string) *Client {
	return &Client{
		Network:  delegate,
		delegate: delegate,
		factory:  NewClientConnFactory(certDirectory, userAgent),
		breaker:  circuitbreaker.New(routerBreakerFailureThreshold, routerBreakerOpenTimeout),
		breakerState: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "gitlab_runner_job_router_circuit_breaker_state",
			Help: "State of the Job Router circuit breaker (0 = closed, 1 = open, 2 = half-open).",
		}),
		breakerTrips: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "gitlab_runner_job_router_circuit_breaker_trips_total",
			Help: "Total number of times the Job Router circuit breaker has tripped open.",
		}),
		breakerFallbacks: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "gitlab_runner_job_router_circuit_breaker_fallbacks_total",
			Help: "Total number of job requests served via direct Rails polling because the Job Router circuit breaker was open or tripped.",
		}),
		discoveryCache: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "gitlab_runner_job_router_discovery_cache_total",
			Help: "Total number of Job Router discovery cache lookups, by result (hit or miss).",
		}, []string{"result"}),
		getJobDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "gitlab_runner_job_router_get_job_duration_seconds",
			Help: "Duration of Job Router GetJob RPCs made by the runner, in seconds.",
			// GetJob is bounded by the request timeout, which can be tens of
			// seconds, so cover that range rather than losing the tail to +Inf as
			// prometheus.DefBuckets (max 10s) would.
			Buckets: []float64{0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60},
		}, []string{"runner", "runner_name", "system_id"}),
	}
}

func (c *Client) Describe(ch chan<- *prometheus.Desc) {
	c.breakerState.Describe(ch)
	c.breakerTrips.Describe(ch)
	c.breakerFallbacks.Describe(ch)
	c.discoveryCache.Describe(ch)
	c.getJobDuration.Describe(ch)
}

func (c *Client) Collect(ch chan<- prometheus.Metric) {
	c.breakerState.Set(float64(c.breaker.State()))
	c.breakerState.Collect(ch)
	c.breakerTrips.Collect(ch)
	c.breakerFallbacks.Collect(ch)
	c.discoveryCache.Collect(ch)
	c.getJobDuration.Collect(ch)
}

func (c *Client) Shutdown() {
	c.factory.Shutdown()
}

func (c *Client) RequestJob(ctx context.Context, config common.RunnerConfig, sessionInfo *common.SessionInfo) (*spec.Job, bool) {
	if !config.IsFeatureFlagOn(featureflags.UseJobRouter) {
		return c.delegate.RequestJob(ctx, config, sessionInfo)
	}

	if !c.breaker.Allow() {
		// Breaker open: skip Relay and serve directly from Rails until it recovers.
		c.breakerFallbacks.Inc()
		return c.delegate.RequestJob(ctx, config, sessionInfo)
	}

	client, disco := c.getClientOrNil(ctx, config)
	if client == nil {
		// A non-nil disco means we have a router URL but could not dial it, which
		// is a Relay failure. A nil disco means no router is configured (e.g. the
		// feature is disabled), which is not.
		if disco != nil && c.breaker.RecordFailure() {
			c.breakerTrips.Inc()
			c.breakerFallbacks.Inc()
			config.Log().WithField("job_router_url", disco.ServerURL).
				Warn("Job router circuit breaker tripped on dial failure, falling back to direct job requests")
		}
		return c.delegate.RequestJob(ctx, config, sessionInfo)
	}
	defer client.Done()

	jobRequest := c.delegate.PrepareJobRequest(config, sessionInfo)
	jobRequestJSON, err := json.Marshal(jobRequest)
	if err != nil {
		config.Log().WithError(err).Error("json.Marshal()")
		return nil, false
	}

	var responseMD metadata.MD
	requestCorrelationID := network.NewCorrelationID()
	start := time.Now()
	job, err := rpc.NewJobRouterClient(client).GetJob(
		metadata.NewOutgoingContext(ctx, metadata.Pairs(
			requestIDMetadataKey, requestCorrelationID,
		)),
		&rpc.GetJobRequest{
			JobRequest: jobRequestJSON,
		},
		grpc.Header(&responseMD),
	)
	c.getJobDuration.WithLabelValues(config.ShortDescription(), config.Name, config.GetSystemID()).
		Observe(time.Since(start).Seconds())
	if err != nil {
		healthy, fallback := c.handleRouterError(err, disco, config)
		if fallback {
			return c.delegate.RequestJob(ctx, config, sessionInfo)
		}
		return nil, healthy
	}

	if c.breaker.RecordSuccess() {
		config.Log().WithField("job_router_url", disco.ServerURL).
			Info("Relay recovered, resuming job router")
	}

	return parseJobResponse(job, responseMD, disco, requestCorrelationID, config)
}

// handleRouterError updates the breaker for a failed GetJob and reports how the
// caller should respond: fallback=true means serve the request from Rails,
// otherwise return (nil, healthy).
func (c *Client) handleRouterError(err error, disco *common.RouterDiscovery, config common.RunnerConfig) (healthy, fallback bool) {
	switch code := status.Code(err); {
	case code == codes.Unimplemented:
		// Deliberate disable: re-discover immediately and fall back to Rails.
		c.breaker.RecordSuccess()
		c.invalidateRouterDiscovery()
		config.Log().Info("Job router is disabled, falling back to direct job requests")
		return false, true
	case isRelayFailure(code):
		if c.breaker.RecordFailure() {
			c.breakerTrips.Inc()
			c.breakerFallbacks.Inc()
			config.Log().WithError(err).WithField("job_router_url", disco.ServerURL).
				Warn("Job router circuit breaker tripped, falling back to direct job requests")
			return false, true
		}
		// Below the trip threshold: treat as transient and keep polling Relay.
		config.Log().WithError(err).Error("Error requesting a job")
		return true, false
	default:
		config.Log().WithError(err).Error("Error requesting a job")
		return false, false
	}
}

// parseJobResponse decodes a successful GetJob response into a job. A response
// with no payload means no job was available (healthy, keep polling).
func parseJobResponse(job *rpc.GetJobResponse, responseMD metadata.MD, disco *common.RouterDiscovery, requestCorrelationID string, config common.RunnerConfig) (*spec.Job, bool) {
	if len(job.JobResponse) == 0 {
		return nil, true
	}
	var response spec.Job
	if err := json.Unmarshal(job.JobResponse, &response); err != nil {
		config.Log().WithError(err).Error("json.Unmarshal()")
		return nil, false
	}
	response.TLSData = disco.TLSData
	if correlationIDs := responseMD[requestIDMetadataKey]; len(correlationIDs) > 0 {
		requestCorrelationID = correlationIDs[0]
	}
	response.JobRequestCorrelationID = requestCorrelationID
	return &response, true
}

func (c *Client) getClientOrNil(ctx context.Context, config common.RunnerConfig) (ClientConn, *common.RouterDiscovery) {
	disco := c.getRouterDiscovery(ctx, config)
	if disco == nil {
		return nil, nil
	}
	conn, err := c.factory.Dial(DialTarget{
		URL:         disco.ServerURL,
		Token:       config.Token,
		TLSCAFile:   config.TLSCAFile, // use the same TLS bits as for the main GitLab URL
		TLSCertFile: config.TLSCertFile,
		TLSKeyFile:  config.TLSKeyFile,
	})
	if err != nil {
		config.Log().WithError(err).Error("Dial")
		return nil, disco
	}
	return conn, disco
}

func (c *Client) getRouterDiscovery(ctx context.Context, config common.RunnerConfig) *common.RouterDiscovery {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.discoExpiresAt.After(time.Now()) {
		c.discoveryCache.WithLabelValues("hit").Inc()
		return c.disco
	}
	c.discoveryCache.WithLabelValues("miss").Inc()
	c.disco = c.delegate.GetRouterDiscovery(ctx, config)
	c.discoExpiresAt = time.Now().Add(discoveryTTL)
	if c.disco != nil {
		config.Log().Info("Using job router at " + c.disco.ServerURL)
	}
	return c.disco
}

func (c *Client) invalidateRouterDiscovery() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.disco = nil
	c.discoExpiresAt = time.Time{}
}
