package commands

import (
	"context"
	"net/url"
	"strconv"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/observability"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	tracesdk "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.40.0"
)

func traceProviderForURLs(r *resource.Resource, urls []string) *tracesdk.TracerProvider {
	var (
		samplerRatio float64
		ratioSet     bool
		exporters    []tracesdk.SpanExporter
	)
	for _, ur := range urls {
		u, err := url.Parse(ur)
		if err != nil {
			// TODO log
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
			// TODO log
			//return nil, fmt.Errorf("unsupported scheme in URL: %q", u.Scheme)
			continue
		}
		exporter, err := otlptracehttp.New(context.Background(), otlpOptions...)
		if err != nil {
			// TODO log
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
				// TODO log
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
