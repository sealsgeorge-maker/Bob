package http_round_tripper

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"
)

type roundTripFunc func(req *http.Request) *http.Response

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req), nil
}

func TestNewFactory(t *testing.T) {
	type TestCase struct {
		name        string
		factoryOpts []FactoryOption
		opts        []Option
		registry    *prometheus.Registry
	}

	tests := []TestCase{
		{
			name: "default configuration",
			factoryOpts: []FactoryOption{
				WithNamespace("namespace"),
				WithLabels("label1", "label2"),
				WithRequestDurationBuckets([]float64{1, 2, 3}),
			},
			opts: []Option{
				WithLabelValues(map[string]string{"label1": "1", "label2": "1"}),
			},
		},
		func() TestCase {
			registry := prometheus.NewRegistry()

			return TestCase{
				name: "injected registerer",
				factoryOpts: []FactoryOption{
					WithNamespace("namespace"),
					WithLabels("label1", "label2"),
					WithRequestDurationBuckets([]float64{1, 2, 3}),
					WithRegisterer(registry),
				},
				opts: []Option{
					WithLabelValues(map[string]string{"label1": "1", "label2": "1"}),
				},
				registry: registry,
			}
		}(),
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// NewFactory unfortunately registers the metrics by default in the global registry which
			// isn't something we can change without breaking backwards compatibility. Isolate these tests by
			// overriding the global defaults with a custom registry, and revert back to the originals after
			// the test.
			originalRegisterer, originalGatherer := prometheus.DefaultRegisterer, prometheus.DefaultGatherer
			t.Cleanup(func() {
				prometheus.DefaultRegisterer = originalRegisterer
				prometheus.DefaultGatherer = originalGatherer
			})

			defaultRegistry := prometheus.NewRegistry()
			prometheus.DefaultRegisterer = defaultRegistry
			prometheus.DefaultGatherer = defaultRegistry

			applyMetrics := NewFactory(tt.factoryOpts...)

			var invoked bool

			roundTripper := applyMetrics(roundTripFunc(func(req *http.Request) *http.Response {
				invoked = true

				return &http.Response{}
			}), tt.opts...)

			r := httptest.NewRequest(http.MethodGet, "http://example.com", nil)
			roundTripper.RoundTrip(r)

			registry := defaultRegistry
			if tt.registry != nil {
				registry = tt.registry

				// If a registry was injected via options, no metrics should be registered
				// into the default registry.
				metrics, err := defaultRegistry.Gather()
				require.NoError(t, err)
				require.Empty(t, metrics)
			}

			metrics := []string{
				"namespace_http_" + inFlightRequestsMetricName,
				"namespace_http_" + requestsTotalMetricName,
			}

			expected := strings.NewReader(`
				# HELP namespace_http_in_flight_requests A gauge of requests currently being handled.
				# TYPE namespace_http_in_flight_requests gauge
				namespace_http_in_flight_requests 0
				# HELP namespace_http_requests_total A counter for total number of requests.
				# TYPE namespace_http_requests_total counter
				namespace_http_requests_total{code="200",label1="1",label2="1",method="get"} 1
			`)
			err := testutil.GatherAndCompare(registry, expected, metrics...)
			require.NoError(t, err)

			// Duration value is unreliable, so let's just check that the metric is counted
			count, err := testutil.GatherAndCount(registry, "namespace_http_"+requestDurationSecondsMetricName)
			require.NoError(t, err)
			require.Equal(t, 1, count)

			require.True(t, invoked, "request was not executed")
		})
	}
}
