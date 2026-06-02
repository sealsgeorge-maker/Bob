package otel

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/sirupsen/logrus"
	prombridge "go.opentelemetry.io/contrib/bridges/prometheus"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	tracesdk "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.40.0"
	oteltrace "go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

const defaultMetricsInterval = 30 * time.Second

// Provider holds the initialized OTel providers.
type Provider struct {
	tracerProvider *tracesdk.TracerProvider
	meterProvider  *metric.MeterProvider
	tracer         oteltrace.Tracer
	metrics        *Metrics
}

// NewProvider creates an OTel provider from the given config.
// Returns nil if OTel is not configured.
// If gatherer is non-nil, existing Prometheus metrics are bridged to OTel.
func NewProvider(cfg *common.OpenTelemetryConfig, gatherer prometheus.Gatherer) (*Provider, error) {
	resolved := resolveConfig(cfg)
	if resolved.tracesEndpoint == "" {
		return nil, nil
	}

	if resolved.tracesEnabled != nil && !*resolved.tracesEnabled {
		return nil, nil
	}

	res := buildResource(resolved.resourceAttrs)

	exporter, err := newExporter(resolved.tracesEndpoint)
	if err != nil {
		return nil, fmt.Errorf("creating OTel trace exporter: %w", err)
	}

	sampler := buildSampler(resolved.tracesSampler, resolved.tracesSamplerArg)

	tp := tracesdk.NewTracerProvider(
		tracesdk.WithResource(res),
		tracesdk.WithBatcher(exporter),
		tracesdk.WithSampler(sampler),
	)

	// Set up MeterProvider with OTLP gRPC exporter
	mp, err := newMeterProvider(res, resolved.tracesEndpoint, gatherer)
	if err != nil {
		logrus.WithError(err).Warn("Failed to initialize OTel MeterProvider, metrics will not be exported")
	} else if mp != nil {
		otel.SetMeterProvider(mp)
	}

	// Set global propagator for W3C trace context
	otel.SetTextMapPropagator(propagation.TraceContext{})
	otel.SetTracerProvider(tp)

	return &Provider{
		tracerProvider: tp,
		meterProvider:  mp,
		tracer:         tp.Tracer("gitlab-runner"),
		metrics:        NewMetrics(),
	}, nil
}

// Tracer returns the OTel tracer.
func (p *Provider) Tracer() oteltrace.Tracer {
	if p == nil {
		return noop.Tracer{}
	}
	return p.tracer
}

// Metrics returns the OTel metrics instruments.
func (p *Provider) Metrics() *Metrics {
	if p == nil {
		return nil
	}
	return p.metrics
}

// Shutdown flushes and shuts down all providers.
func (p *Provider) Shutdown(ctx context.Context) error {
	if p == nil {
		return nil
	}
	var errs []error
	if p.tracerProvider != nil {
		if err := p.tracerProvider.Shutdown(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	if p.meterProvider != nil {
		if err := p.meterProvider.Shutdown(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("shutting down OTel providers: %v", errs)
	}
	return nil
}

func newMeterProvider(res *resource.Resource, endpoint string, gatherer prometheus.Gatherer) (*metric.MeterProvider, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, err
	}

	var opts []otlpmetricgrpc.Option
	switch u.Scheme {
	case "grpc":
		opts = append(opts, otlpmetricgrpc.WithEndpoint(u.Host), otlpmetricgrpc.WithInsecure())
	case "grpcs":
		opts = append(opts, otlpmetricgrpc.WithEndpoint(u.Host))
	default:
		// For HTTP endpoints, skip metric export (gRPC only for now)
		return nil, nil
	}

	exp, err := otlpmetricgrpc.New(context.Background(), opts...)
	if err != nil {
		return nil, fmt.Errorf("creating metric exporter: %w", err)
	}

	readerOpts := []metric.PeriodicReaderOption{
		metric.WithInterval(defaultMetricsInterval),
	}
	if gatherer != nil {
		readerOpts = append(readerOpts, metric.WithProducer(prombridge.NewMetricProducer(prombridge.WithGatherer(gatherer))))
	}

	mp := metric.NewMeterProvider(
		metric.WithResource(res),
		metric.WithReader(metric.NewPeriodicReader(exp, readerOpts...)),
	)
	return mp, nil
}

type resolvedConfig struct {
	tracesEndpoint   string
	tracesSampler    string
	tracesSamplerArg string
	resourceAttrs    map[string]string
	tracesEnabled    *bool
}

func resolveConfig(cfg *common.OpenTelemetryConfig) resolvedConfig {
	rc := resolvedConfig{}

	// Config takes priority over env vars
	if cfg != nil {
		rc.tracesEndpoint = cfg.TracesEndpoint
		if rc.tracesEndpoint == "" {
			rc.tracesEndpoint = cfg.Endpoint
		}
		rc.tracesSampler = cfg.TracesSampler
		rc.tracesSamplerArg = cfg.TracesSamplerArg
		rc.resourceAttrs = cfg.ResourceAttrs
		rc.tracesEnabled = cfg.TracesEnabled
	}

	// Fall back to env vars
	if rc.tracesEndpoint == "" {
		rc.tracesEndpoint = os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT")
	}
	if rc.tracesEndpoint == "" {
		rc.tracesEndpoint = os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")
	}
	if rc.tracesSampler == "" {
		rc.tracesSampler = os.Getenv("OTEL_TRACES_SAMPLER")
	}
	if rc.tracesSamplerArg == "" {
		rc.tracesSamplerArg = os.Getenv("OTEL_TRACES_SAMPLER_ARG")
	}

	// Merge env resource attributes
	if rc.resourceAttrs == nil {
		rc.resourceAttrs = make(map[string]string)
	}
	if envAttrs := os.Getenv("OTEL_RESOURCE_ATTRIBUTES"); envAttrs != "" {
		parseResourceAttributes(envAttrs, rc.resourceAttrs)
	}
	if svcName := os.Getenv("OTEL_SERVICE_NAME"); svcName != "" {
		rc.resourceAttrs["service.name"] = svcName
	}

	return rc
}

func parseResourceAttributes(s string, into map[string]string) {
	// Format: key1=value1,key2=value2
	for _, pair := range splitComma(s) {
		k, v, ok := splitEquals(pair)
		if ok && k != "" {
			into[k] = v
		}
	}
}

func splitComma(s string) []string {
	var parts []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ',' {
			parts = append(parts, s[start:i])
			start = i + 1
		}
	}
	parts = append(parts, s[start:])
	return parts
}

func splitEquals(s string) (string, string, bool) {
	for i := 0; i < len(s); i++ {
		if s[i] == '=' {
			return s[:i], s[i+1:], true
		}
	}
	return "", "", false
}

func buildResource(attrs map[string]string) *resource.Resource {
	kvs := []attribute.KeyValue{
		semconv.ServiceVersion(common.AppVersion.Version),
	}

	// Default service name unless overridden
	serviceName := "gitlab-runner"
	if v, ok := attrs["service.name"]; ok && v != "" {
		serviceName = v
	}
	kvs = append(kvs, semconv.ServiceName(serviceName))

	for k, v := range attrs {
		if k == "service.name" {
			continue
		}
		kvs = append(kvs, attribute.String(k, v))
	}

	return resource.NewWithAttributes(semconv.SchemaURL, kvs...)
}

func buildSampler(name, arg string) tracesdk.Sampler {
	switch name {
	case "always_off":
		return tracesdk.NeverSample()
	case "traceidratio":
		ratio := parseRatio(arg)
		return tracesdk.TraceIDRatioBased(ratio)
	case "parentbased_traceidratio":
		ratio := parseRatio(arg)
		return tracesdk.ParentBased(tracesdk.TraceIDRatioBased(ratio))
	case "parentbased_always_on":
		return tracesdk.ParentBased(tracesdk.AlwaysSample())
	case "parentbased_always_off":
		return tracesdk.ParentBased(tracesdk.NeverSample())
	default: // "always_on" or empty
		return tracesdk.AlwaysSample()
	}
}

func parseRatio(s string) float64 {
	if s == "" {
		return 1.0
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		logrus.WithError(err).Warnf("Invalid traces_sampler_arg %q, defaulting to 1.0", s)
		return 1.0
	}
	return v
}

func newExporter(endpoint string) (tracesdk.SpanExporter, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, fmt.Errorf("parsing endpoint URL %q: %w", endpoint, err)
	}

	ctx := context.Background()

	var client otlptrace.Client
	switch u.Scheme {
	case "http":
		client = otlptracehttp.NewClient(
			otlptracehttp.WithEndpoint(u.Host),
			otlptracehttp.WithURLPath(u.Path),
			otlptracehttp.WithInsecure(),
		)
	case "https":
		client = otlptracehttp.NewClient(
			otlptracehttp.WithEndpoint(u.Host),
			otlptracehttp.WithURLPath(u.Path),
		)
	case "grpc":
		client = otlptracegrpc.NewClient(
			otlptracegrpc.WithEndpoint(u.Host),
			otlptracegrpc.WithInsecure(),
		)
	case "grpcs":
		client = otlptracegrpc.NewClient(
			otlptracegrpc.WithEndpoint(u.Host),
		)
	default:
		return nil, fmt.Errorf("unsupported OTel endpoint scheme %q", u.Scheme)
	}

	return otlptrace.New(ctx, client)
}
