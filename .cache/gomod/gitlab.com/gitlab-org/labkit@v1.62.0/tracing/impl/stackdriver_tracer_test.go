//go:build tracer_static && tracer_static_stackdriver

package impl

import (
	"fmt"
	"math"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"contrib.go.opencensus.io/exporter/stackdriver"
	"github.com/opentracing/opentracing-go"
	"github.com/opentracing/opentracing-go/ext"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.opencensus.io/trace"
)

type unsupportedType struct{}

func TestOcSpanAdapterCastToAttribute(t *testing.T) {
	const errChunked = "string is exceeding the maximum attribute length of 256; it has been chunked"

	tests := []struct {
		name  string
		key   string
		value any
		want  []trace.Attribute
	}{
		{
			name:  "true",
			key:   "foo",
			value: true,
			want:  []trace.Attribute{trace.BoolAttribute("foo", true)},
		},
		{
			name:  "false",
			key:   "foo",
			value: false,
			want:  []trace.Attribute{trace.BoolAttribute("foo", false)},
		},
		{
			name:  "0",
			key:   "foo",
			value: 0,
			want:  []trace.Attribute{trace.Int64Attribute("foo", 0)},
		},
		{
			name:  "42",
			key:   "foo",
			value: 42,
			want:  []trace.Attribute{trace.Int64Attribute("foo", 42)},
		},
		{
			name:  "small unsigned integer",
			key:   "foo",
			value: uint(4211),
			want:  []trace.Attribute{trace.Int64Attribute("foo", 4211)},
		},
		{
			name:  "unsigned integer exceeding int64 range",
			key:   "foo",
			value: uint64(math.MaxInt64 + math.MaxInt32),
			want: []trace.Attribute{
				trace.StringAttribute("foo", strconv.FormatUint(math.MaxInt64+math.MaxInt32, 10)),
			},
		},
		{
			name:  "42.1",
			key:   "foo",
			value: 42.1,
			want:  []trace.Attribute{trace.Float64Attribute("foo", 42.1)},
		},
		{
			name:  "short string",
			key:   "foo",
			value: "bar",
			want:  []trace.Attribute{trace.StringAttribute("foo", "bar")},
		},
		{
			name:  "empty string",
			key:   "foo",
			value: "",
			want:  []trace.Attribute{trace.StringAttribute("foo", "")},
		},
		{
			name:  "string length 255",
			key:   "foo",
			value: strings.Repeat("a", 255),
			want:  []trace.Attribute{trace.StringAttribute("foo", strings.Repeat("a", 255))},
		},
		{
			name:  "string length 256",
			key:   "foo",
			value: strings.Repeat("a", 256),
			want:  []trace.Attribute{trace.StringAttribute("foo", strings.Repeat("a", 256))},
		},
		{
			name:  "string length 257",
			key:   "foo",
			value: strings.Repeat("a", 257),
			want: []trace.Attribute{
				trace.StringAttribute("foo", strings.Repeat("a", 256)),
				trace.StringAttribute("foo.1", strings.Repeat("a", 1)),
				trace.StringAttribute("foo.error", errChunked),
			},
		},
		{
			name:  "string length 511",
			key:   "foo",
			value: strings.Repeat("a", 511),
			want: []trace.Attribute{
				trace.StringAttribute("foo", strings.Repeat("a", 256)),
				trace.StringAttribute("foo.1", strings.Repeat("a", 255)),
				trace.StringAttribute("foo.error", errChunked),
			},
		},
		{
			name:  "string length 512",
			key:   "foo",
			value: strings.Repeat("a", 512),
			want: []trace.Attribute{
				trace.StringAttribute("foo", strings.Repeat("a", 256)),
				trace.StringAttribute("foo.1", strings.Repeat("a", 256)),
				trace.StringAttribute("foo.error", errChunked),
			},
		},
		{
			name:  "string length 513",
			key:   "foo",
			value: strings.Repeat("a", 513),
			want: []trace.Attribute{
				trace.StringAttribute("foo", strings.Repeat("a", 256)),
				trace.StringAttribute("foo.1", strings.Repeat("a", 256)),
				trace.StringAttribute("foo.2", strings.Repeat("a", 1)),
				trace.StringAttribute("foo.error", errChunked),
			},
		},
		{
			name:  "unsupported type",
			key:   "foo",
			value: unsupportedType{},
			want: []trace.Attribute{
				trace.StringAttribute("foo", "{}"),
				trace.StringAttribute("foo.error", "unknown type: impl.unsupportedType"),
			},
		},
		{
			name: "net.url type",
			key:  "http.url",
			value: func() *url.URL {
				u, _ := url.Parse("https://example.com")
				return u
			}(),
			want: []trace.Attribute{
				trace.StringAttribute("http.url", "https://example.com"),
			},
		},
		{
			name:  "span.kind",
			key:   "span.kind",
			value: ext.SpanKindRPCServerEnum,
			want: []trace.Attribute{
				trace.StringAttribute("span.kind", "server"),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := castToAttribute(tt.key, tt.value) //nolint

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("castToAttribute() got = %v, want %v", got, tt.want)
			}
		})
	}
}
func TestIsSampled_stackdriver(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		desc    string
		sampled bool
	}{
		{
			desc:    "stackdriver sampled",
			sampled: true,
		},
		{
			desc:    "stackdriver not sampled",
			sampled: false,
		},
	} {
		t.Run(tc.desc, func(t *testing.T) {
			stackdriverTracer := &adapterTracer{nil}
			if tc.sampled {
				trace.ApplyConfig(trace.Config{DefaultSampler: trace.AlwaysSample()})
			} else {
				trace.ApplyConfig(trace.Config{DefaultSampler: trace.NeverSample()})
			}

			span := stackdriverTracer.StartSpan("rootSpan")
			for i := range 10 {
				require.Equal(t, tc.sampled, IsSampled(span))
				span = stackdriverTracer.StartSpan(fmt.Sprintf("span%d", i), opentracing.ChildOf(span.Context()))
			}
		})
	}
}

func TestNewStackdriverConfig(t *testing.T) {
	cases := []struct {
		name    string
		config  map[string]string
		want    *stackdriverConfig
		wantErr string
	}{
		{
			name: "with project ID",
			config: map[string]string{
				"project_id": "unittest",
			},
			want: &stackdriverConfig{
				options: &stackdriver.Options{
					ProjectID: "unittest",
				},
			},
		},
		{
			name: "with service name",
			config: map[string]string{
				"service_name": "unittest",
			},
			want: &stackdriverConfig{
				serviceName: "unittest",
				options: &stackdriver.Options{
					DefaultTraceAttributes: map[string]any{
						ServiceNameKey: "unittest",
					},
				},
			},
		},
		{
			name: "with location",
			config: map[string]string{
				"location": "us-central1",
			},
			want: &stackdriverConfig{
				options: &stackdriver.Options{
					Location: "us-central1",
				},
			},
		},
		{
			name: "with bundle delay threshold",
			config: map[string]string{
				"bundle_delay_threshold": "5s",
			},
			want: &stackdriverConfig{
				options: &stackdriver.Options{
					BundleDelayThreshold: 5 * time.Second,
				},
			},
		},
		{
			name: "with invalid bundle delay threshold",
			config: map[string]string{
				"bundle_delay_threshold": "invalid",
			},
			wantErr: "time: invalid duration",
		},
		{
			name: "with bundle count threshold",
			config: map[string]string{
				"bundle_count_threshold": "100",
			},
			want: &stackdriverConfig{
				options: &stackdriver.Options{
					BundleCountThreshold: 100,
				},
			},
		},
		{
			name: "with invalid bundle count threshold",
			config: map[string]string{
				"bundle_count_threshold": "not-a-number",
			},
			wantErr: "not-a-number",
		},
		{
			name: "with trace spans buffer max bytes",
			config: map[string]string{
				"trace_spans_buffer_max_bytes": "1048576",
			},
			want: &stackdriverConfig{
				options: &stackdriver.Options{
					TraceSpansBufferMaxBytes: 1048576,
				},
			},
		},
		{
			name: "with invalid trace spans buffer max bytes",
			config: map[string]string{
				"trace_spans_buffer_max_bytes": "not-a-number",
			},
			wantErr: "not-a-number",
		},
		{
			name: "with timeout",
			config: map[string]string{
				"timeout": "30s",
			},
			want: &stackdriverConfig{
				options: &stackdriver.Options{
					Timeout: 30 * time.Second,
				},
			},
		},
		{
			name: "with invalid timeout",
			config: map[string]string{
				"timeout": "not-a-duration",
			},
			wantErr: "time: invalid duration",
		},
		{
			name: "with number of workers",
			config: map[string]string{
				"number_of_workers": "10",
			},
			want: &stackdriverConfig{
				options: &stackdriver.Options{
					NumberOfWorkers: 10,
				},
			},
		},
		{
			name: "with invalid number of workers",
			config: map[string]string{
				"number_of_workers": "not-a-number",
			},
			wantErr: "not-a-number",
		},
		{
			name: "with sampler probability",
			config: map[string]string{
				"sampler_probability": "0.5",
			},
			want: &stackdriverConfig{
				options: &stackdriver.Options{},
			},
		},
		{
			name: "with invalid sampler probability",
			config: map[string]string{
				"sampler_probability": "not-a-float",
			},
			wantErr: "not-a-float",
		},
		{
			name: "with all valid options",
			config: map[string]string{
				"project_id":                   "test-project",
				"service_name":                 "test-service",
				"location":                     "us-west1",
				"bundle_delay_threshold":       "10s",
				"bundle_count_threshold":       "50",
				"trace_spans_buffer_max_bytes": "2097152",
				"timeout":                      "1m",
				"number_of_workers":            "5",
				"sampler_probability":          "0.75",
			},
			want: &stackdriverConfig{
				serviceName: "test-service",
				options: &stackdriver.Options{
					ProjectID:                "test-project",
					Location:                 "us-west1",
					BundleDelayThreshold:     10 * time.Second,
					BundleCountThreshold:     50,
					TraceSpansBufferMaxBytes: 2097152,
					Timeout:                  time.Minute,
					NumberOfWorkers:          5,
					DefaultTraceAttributes: map[string]any{
						ServiceNameKey: "test-service",
					},
				},
			},
		},
		{
			name: "with unknown option (should be ignored with log)",
			config: map[string]string{
				"project_id":     "test",
				"unknown_option": "value",
			},
			want: &stackdriverConfig{
				options: &stackdriver.Options{
					ProjectID: "test",
				},
			},
		},
		{
			name:   "empty config",
			config: map[string]string{},
			want: &stackdriverConfig{
				options: &stackdriver.Options{},
			},
		},
		{
			name: "service name with existing default attributes",
			config: map[string]string{
				"service_name": "test-service",
				"project_id":   "test-project",
			},
			want: &stackdriverConfig{
				serviceName: "test-service",
				options: &stackdriver.Options{
					ProjectID: "test-project",
					DefaultTraceAttributes: map[string]any{
						ServiceNameKey: "test-service",
					},
				},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := newStackdriverConfig(tc.config)

			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}

			require.NoError(t, err)

			// trace.Sampler is a function pointer and therefore not something we can compare.
			assert.NotNil(t, got.sampler)
			got.sampler = nil

			require.Equal(t, tc.want, got)
		})
	}
}
