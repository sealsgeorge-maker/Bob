package snowplow

import (
	"github.com/prometheus/client_golang/prometheus"
	labkitsnowplow "gitlab.com/gitlab-org/labkit/v2/events/snowplow"
	"gitlab.com/gitlab-org/labkit/v2/events/snowplow/oidc"
)

type options struct {
	CollectorURI string
	AppID        string

	// Category is the Snowplow structured event category for billing events.
	// Required by the labkit billing API.
	Category string

	// Realm identifies the deployment type: "SaaS", "Dedicated", or "SM"
	Realm string

	// DeploymentType is the deployment_type field in the billing schema.
	// Valid values: "dedicated", ".com", "self-managed"
	DeploymentType string

	// Metadata is merged into every event's metadata map.
	// Useful for static fields like runner_type, job_environment_*, etc.
	Metadata map[string]string

	OIDCOptions []oidc.Option
	EnableOIDC  bool

	// Callback is called after each send loop with aggregated results.
	Callback labkitsnowplow.SendCallback

	promRegistry *prometheus.Registry

	batchDeliveryDurationBuckets []float64
}

type Option func(*options)

func setupOptions(collectorURI string, o ...Option) options {
	opts := options{
		CollectorURI:                 collectorURI,
		AppID:                        "gitlab-runner",
		Category:                     "runner_compute_usage",
		Realm:                        "Dedicated",
		DeploymentType:               "dedicated",
		batchDeliveryDurationBuckets: nil,
	}

	for _, opt := range o {
		opt(&opts)
	}

	return opts
}

func WithAppID(appID string) Option {
	return func(o *options) {
		o.AppID = appID
	}
}

func WithCategory(category string) Option {
	return func(o *options) {
		o.Category = category
	}
}

func WithRealm(realm string) Option {
	return func(o *options) {
		o.Realm = realm
	}
}

func WithDeploymentType(deploymentType string) Option {
	return func(o *options) {
		o.DeploymentType = deploymentType
	}
}

func WithMetadata(metadata map[string]string) Option {
	return func(o *options) {
		o.Metadata = metadata
	}
}

// WithOIDC enables OIDC-based authentication for requests to the Snowplow collector.
// The OIDC token source auto-detects the cloud provider (AWS or GCP) and generates
// ID tokens accordingly.
func WithOIDC(oidcOpts ...oidc.Option) Option {
	return func(o *options) {
		o.EnableOIDC = true
		o.OIDCOptions = oidcOpts
	}
}

func WithCallback(cb labkitsnowplow.SendCallback) Option {
	return func(o *options) {
		o.Callback = cb
	}
}

func WithPrometheusRegistry(r *prometheus.Registry) Option {
	return func(o *options) {
		o.promRegistry = r
	}
}

func WithBatchDeliveryDurationBuckets(buckets []float64) Option {
	return func(o *options) {
		o.batchDeliveryDurationBuckets = buckets
	}
}
