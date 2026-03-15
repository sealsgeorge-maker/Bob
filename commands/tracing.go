package commands

import (
	"context"
	"net/url"
	"strconv"
	"time"

	"github.com/sirupsen/logrus"
	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/observability"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	tracesdk "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.40.0"
	oteltrace "go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

const (
	tracerName           = "gitlab-ci-runner"
	spanNameJobExecution = "job_execution"
)

func tracerContext(ctx context.Context, log *logrus.Entry, tracingFeature *spec.Tracing) context.Context {
	if tracingFeature == nil {
		return ctx
	}
	traceID, err := oteltrace.TraceIDFromHex(tracingFeature.TraceID)
	if err != nil {
		log.WithError(err).Warn("Failed to parse trace ID")
		return ctx
	}
	var spanID oteltrace.SpanID
	if tracingFeature.SpanParentID != "" {
		spanID, err = oteltrace.SpanIDFromHex(tracingFeature.SpanParentID)
		if err != nil {
			log.WithError(err).Warn("Failed to parse span ID")
			// Continue anyway
		}
	}
	return oteltrace.ContextWithSpanContext(ctx, oteltrace.NewSpanContext(oteltrace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: oteltrace.FlagsSampled, // we got the trace feature set, so presumably the server wants the Runner to trace this job.
		Remote:     true,
	}))
}

func tracer(log *logrus.Entry, tracingFeature *spec.Tracing) (oteltrace.Tracer, func() error) {
	if tracingFeature == nil || len(tracingFeature.OTELEndpoints) == 0 {
		return noop.Tracer{}, nopStop
	}
	r, err := constructOTELResource()
	if err != nil {
		log.WithError(err).Warn("Error constructing OTEL resource")
		return noop.Tracer{}, nopStop
	}
	tp := traceProviderForURLs(log, r, tracingFeature.OTELEndpoints)
	if tp == nil {
		return noop.Tracer{}, nopStop
	}
	tpStop := func() error { //nolint:contextcheck
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return tp.Shutdown(ctx)
	}
	return tp.Tracer(tracerName), tpStop
}

func nopStop() error {
	return nil
}

//nolint:gocognit
func traceProviderForURLs(log *logrus.Entry, r *resource.Resource, urls []string) *tracesdk.TracerProvider {
	var (
		samplerRatio float64
		ratioSet     bool
		exporters    []tracesdk.SpanExporter
	)
	for _, ur := range urls {
		u, err := url.Parse(ur)
		if err != nil {
			log.WithError(err).Warn("Error parsing OTEL URL")
			continue
		}

		var otlpOptions []otlptracehttp.Option

		switch u.Scheme {
		case "otlp":
			otlpOptions = append(otlpOptions,
				otlptracehttp.WithEndpoint(u.Host),
				otlptracehttp.WithURLPath(u.Path),
				otlptracehttp.WithInsecure(),
			)
		case "otlps", "otlp+tls":
			otlpOptions = append(otlpOptions,
				otlptracehttp.WithEndpoint(u.Host),
				otlptracehttp.WithURLPath(u.Path),
			)
		default:
			log.Warn("Unsupported scheme in URL: ", u.Scheme)
			continue
		}
		exporter, err := otlptracehttp.New(context.Background(), otlpOptions...)
		if err != nil {
			log.WithError(err).Warn("Error constructing OTLP exporter")
			continue
		}
		exporters = append(exporters, exporter)

		q := u.Query()

		sampler := q.Get("sampler")
		param := q.Get("sampler_param")

		switch sampler {
		case "const":
			switch param {
			case "1":
				samplerRatio = max(samplerRatio, 1)
				ratioSet = true
			case "0":
				samplerRatio = max(samplerRatio, 0)
				ratioSet = true
			}
		case "probabilistic":
			rate, err := strconv.ParseFloat(param, 64)
			if err != nil {
				log.WithError(err).Warn("Error parsing sampler rate")
			} else {
				samplerRatio = max(samplerRatio, rate)
				ratioSet = true
			}
		}
	}
	var exporter tracesdk.SpanExporter
	switch len(exporters) {
	case 0:
		return nil
	case 1:
		exporter = exporters[0]
	default:
		exporter = &observability.MultiSpanExporter{
			Exporters: exporters,
		}
	}
	if !ratioSet {
		samplerRatio = 1
	}
	return tracesdk.NewTracerProvider(
		tracesdk.WithResource(r),
		tracesdk.WithBatcher(exporter),
		tracesdk.WithSampler(tracesdk.ParentBased(tracesdk.TraceIDRatioBased(samplerRatio))),
	)
}

func constructOTELResource() (*resource.Resource, error) {
	return resource.Merge(
		resource.Default(),
		resource.NewWithAttributes(
			semconv.SchemaURL,
			semconv.ServiceName("runner"),
			semconv.ServiceVersion(common.AppVersion.Version),
		),
	)
}
