//go:build !integration

package otel

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/trace/noop"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

func TestNewProvider_NilConfig(t *testing.T) {
	p, err := NewProvider(nil, nil)
	assert.NoError(t, err)
	assert.Nil(t, p)
}

func TestNewProvider_EmptyConfig(t *testing.T) {
	p, err := NewProvider(&common.OpenTelemetryConfig{}, nil)
	assert.NoError(t, err)
	assert.Nil(t, p)
}

func TestNewProvider_TracesDisabled(t *testing.T) {
	disabled := false
	p, err := NewProvider(&common.OpenTelemetryConfig{
		Endpoint:      "http://localhost:4318",
		TracesEnabled: &disabled,
	}, nil)
	assert.NoError(t, err)
	assert.Nil(t, p)
}

func TestNewProvider_ValidHTTPEndpoint(t *testing.T) {
	p, err := NewProvider(&common.OpenTelemetryConfig{
		Endpoint: "http://localhost:4318",
	}, nil)
	require.NoError(t, err)
	require.NotNil(t, p)
	assert.NotNil(t, p.Tracer())
	_ = p.Shutdown(t.Context()) // may error without a collector
}

func TestNewProvider_ValidGRPCEndpoint(t *testing.T) {
	p, err := NewProvider(&common.OpenTelemetryConfig{
		Endpoint: "grpc://localhost:4317",
	}, nil)
	require.NoError(t, err)
	require.NotNil(t, p)
	_ = p.Shutdown(t.Context()) // may error without a collector
}

func TestNewProvider_TracesEndpointOverridesEndpoint(t *testing.T) {
	p, err := NewProvider(&common.OpenTelemetryConfig{
		Endpoint:       "http://should-not-use:4318",
		TracesEndpoint: "grpc://localhost:4317",
	}, nil)
	require.NoError(t, err)
	require.NotNil(t, p)
	_ = p.Shutdown(t.Context()) // may error without a collector
}

func TestNewProvider_InvalidScheme(t *testing.T) {
	p, err := NewProvider(&common.OpenTelemetryConfig{
		Endpoint: "ftp://localhost:4318",
	}, nil)
	assert.Error(t, err)
	assert.Nil(t, p)
}

func TestNewProvider_EnvVarFallback(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://localhost:4318")
	p, err := NewProvider(&common.OpenTelemetryConfig{}, nil)
	require.NoError(t, err)
	require.NotNil(t, p)
	_ = p.Shutdown(t.Context())
}

func TestNewProvider_EnvVarTracesEndpointPriority(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "http://localhost:4318")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "ftp://should-not-use:9999")
	p, err := NewProvider(&common.OpenTelemetryConfig{}, nil)
	require.NoError(t, err)
	require.NotNil(t, p)
	_ = p.Shutdown(t.Context())
}

func TestProvider_Tracer_NilProvider(t *testing.T) {
	var p *Provider
	tracer := p.Tracer()
	assert.IsType(t, noop.Tracer{}, tracer)
}

func TestProvider_Shutdown_NilProvider(t *testing.T) {
	var p *Provider
	assert.NoError(t, p.Shutdown(t.Context()))
}

func TestResolveConfig_MergesEnvResourceAttributes(t *testing.T) {
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "env.key1=val1,env.key2=val2")
	t.Setenv("OTEL_SERVICE_NAME", "my-runner")

	cfg := &common.OpenTelemetryConfig{
		ResourceAttrs: map[string]string{"config.key": "config.val"},
	}
	rc := resolveConfig(cfg)

	assert.Equal(t, "val1", rc.resourceAttrs["env.key1"])
	assert.Equal(t, "val2", rc.resourceAttrs["env.key2"])
	assert.Equal(t, "my-runner", rc.resourceAttrs["service.name"])
	assert.Equal(t, "config.val", rc.resourceAttrs["config.key"])
}

func TestResolveConfig_ConfigOverridesEnvSampler(t *testing.T) {
	t.Setenv("OTEL_TRACES_SAMPLER", "always_off")
	t.Setenv("OTEL_TRACES_SAMPLER_ARG", "0.5")

	cfg := &common.OpenTelemetryConfig{
		TracesSampler:    "always_on",
		TracesSamplerArg: "0.9",
	}
	rc := resolveConfig(cfg)

	assert.Equal(t, "always_on", rc.tracesSampler)
	assert.Equal(t, "0.9", rc.tracesSamplerArg)
}

func TestBuildSampler(t *testing.T) {
	tests := []struct {
		name string
		arg  string
	}{
		{"always_on", ""},
		{"always_off", ""},
		{"traceidratio", "0.5"},
		{"parentbased_traceidratio", "0.1"},
		{"parentbased_always_on", ""},
		{"parentbased_always_off", ""},
		{"", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := buildSampler(tt.name, tt.arg)
			assert.NotNil(t, s)
		})
	}
}

func TestParseRatio(t *testing.T) {
	assert.Equal(t, 1.0, parseRatio(""))
	assert.Equal(t, 0.5, parseRatio("0.5"))
	assert.Equal(t, 1.0, parseRatio("not-a-number"))
}

func TestParseResourceAttributes(t *testing.T) {
	m := make(map[string]string)
	parseResourceAttributes("k1=v1,k2=v2,k3=val=ue", m)
	assert.Equal(t, "v1", m["k1"])
	assert.Equal(t, "v2", m["k2"])
	assert.Equal(t, "val=ue", m["k3"])
}
