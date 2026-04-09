package log

import (
	"context"
	"net"
	"testing"

	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors"
	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/logging"
	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/gitlab-org/labkit/correlation"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

func TestGrpcAccessLogField_BitFlags(t *testing.T) {
	tests := []struct {
		name     string
		fields   GrpcAccessLogField
		check    GrpcAccessLogField
		expected bool
	}{
		{
			name:     "single field enabled",
			fields:   GrpcCorrelationID,
			check:    GrpcCorrelationID,
			expected: true,
		},
		{
			name:     "single field disabled",
			fields:   GrpcCorrelationID,
			check:    GrpcService,
			expected: false,
		},
		{
			name:     "multiple fields enabled",
			fields:   GrpcCorrelationID | GrpcService | GrpcStatus,
			check:    GrpcService,
			expected: true,
		},
		{
			name:     "check default fields - correlation ID",
			fields:   defaultGrpcEnabledFields,
			check:    GrpcCorrelationID,
			expected: true,
		},
		{
			name:     "check default fields - system",
			fields:   defaultGrpcEnabledFields,
			check:    GrpcSystem,
			expected: true,
		},
		{
			name:     "check default fields - remote IP",
			fields:   defaultGrpcEnabledFields,
			check:    GrpcRemoteIP,
			expected: true,
		},
		{
			name:     "check default fields - request size",
			fields:   defaultGrpcEnabledFields,
			check:    GrpcRequestSize,
			expected: true,
		},
		{
			name:     "check default fields - service not included",
			fields:   defaultGrpcEnabledFields,
			check:    GrpcService,
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.fields&tt.check != 0
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestApplyGrpcAccessLoggerOptions(t *testing.T) {
	customLogger := logrus.New()
	extraFieldsFunc := func(ctx context.Context) Fields {
		return Fields{"custom": "field"}
	}
	events := []logging.LoggableEvent{logging.StartCall, logging.FinishCall}
	xffFunc := func(sip string) bool {
		return sip == "trusted-ip"
	}
	trustedProxies := []string{"10.0.0.1", "10.0.0.2"}
	combinedEvents := []logging.LoggableEvent{logging.StartCall}

	tests := []struct {
		name       string
		options    []GrpcAccessLoggerOption
		assertions func(*testing.T, *grpcAccessLoggerConfig)
	}{
		{
			name:    "default configuration",
			options: nil,
			assertions: func(t *testing.T, config *grpcAccessLoggerConfig) {
				t.Helper()
				assert.NotNil(t, config.logger)
				assert.Nil(t, config.extraFields)
				assert.Equal(t, defaultGrpcEnabledFields, config.fields)
				assert.Equal(t, []logging.LoggableEvent{logging.FinishCall}, config.logEvents)
				assert.True(t, config.xffAllowed("any-ip"))
				assert.Empty(t, config.trustedProxies)
			},
		},
		{
			name:    "with custom logger",
			options: []GrpcAccessLoggerOption{WithGrpcAccessLogger(customLogger)},
			assertions: func(t *testing.T, config *grpcAccessLoggerConfig) {
				t.Helper()
				assert.Equal(t, customLogger, config.logger)
			},
		},
		{
			name:    "with extra fields",
			options: []GrpcAccessLoggerOption{WithGrpcExtraFields(extraFieldsFunc)},
			assertions: func(t *testing.T, config *grpcAccessLoggerConfig) {
				t.Helper()
				assert.NotNil(t, config.extraFields)
				fields := config.extraFields(context.Background())
				assert.Equal(t, "field", fields["custom"])
			},
		},
		{
			name:    "with excluded fields",
			options: []GrpcAccessLoggerOption{WithGrpcFieldsExcluded(GrpcSystem | GrpcRemoteIP)},
			assertions: func(t *testing.T, config *grpcAccessLoggerConfig) {
				t.Helper()
				assert.False(t, config.fields&GrpcSystem != 0)
				assert.False(t, config.fields&GrpcRemoteIP != 0)
				assert.True(t, config.fields&GrpcCorrelationID != 0)
				assert.True(t, config.fields&GrpcRequestSize != 0)
			},
		},
		{
			name:    "with log events",
			options: []GrpcAccessLoggerOption{WithGrpcLogEvents(events...)},
			assertions: func(t *testing.T, config *grpcAccessLoggerConfig) {
				t.Helper()
				assert.Equal(t, events, config.logEvents)
			},
		},
		{
			name:    "with XFF allowed function",
			options: []GrpcAccessLoggerOption{WithGrpcXFFAllowed(xffFunc)},
			assertions: func(t *testing.T, config *grpcAccessLoggerConfig) {
				t.Helper()
				assert.True(t, config.xffAllowed("trusted-ip"))
				assert.False(t, config.xffAllowed("untrusted-ip"))
			},
		},
		{
			name:    "with trusted proxies",
			options: []GrpcAccessLoggerOption{WithGrpcTrustedProxies(trustedProxies)},
			assertions: func(t *testing.T, config *grpcAccessLoggerConfig) {
				t.Helper()
				assert.Equal(t, trustedProxies, config.trustedProxies)
			},
		},
		{
			name: "multiple options combined",
			options: []GrpcAccessLoggerOption{
				WithGrpcAccessLogger(customLogger),
				WithGrpcFieldsExcluded(GrpcSystem),
				WithGrpcLogEvents(combinedEvents...),
			},
			assertions: func(t *testing.T, config *grpcAccessLoggerConfig) {
				t.Helper()
				assert.Equal(t, customLogger, config.logger)
				assert.False(t, config.fields&GrpcSystem != 0)
				assert.Equal(t, combinedEvents, config.logEvents)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := applyGrpcAccessLoggerOptions(tt.options)
			tt.assertions(t, &config)
		})
	}
}

func TestUnaryServerInterceptor(t *testing.T) {
	tests := []struct {
		name    string
		options []GrpcAccessLoggerOption
		handler func(ctx context.Context, req any) (any, error)
		ctx     context.Context
		assert  func(t *testing.T, entries []logrus.Entry, err error, resp any)
	}{
		{
			name: "successful call",
			handler: func(ctx context.Context, req any) (any, error) {
				return &emptypb.Empty{}, nil
			},
			ctx: peer.NewContext(context.Background(), &peer.Peer{
				Addr: &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 1234},
			}),
			assert: func(t *testing.T, entries []logrus.Entry, err error, resp any) {
				t.Helper()
				assert.NoError(t, err)
				assert.NotNil(t, resp)
				assert.NotEmpty(t, entries)
			},
		},
		{
			name: "call with error",
			handler: func(ctx context.Context, req any) (any, error) {
				return nil, status.Error(codes.Internal, "internal error")
			},
			ctx: peer.NewContext(context.Background(), &peer.Peer{
				Addr: &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 1234},
			}),
			assert: func(t *testing.T, entries []logrus.Entry, err error, resp any) {
				t.Helper()
				assert.Error(t, err)
				assert.Nil(t, resp)
				assert.NotEmpty(t, entries)
				// Check for error log
				errorEntry := findLogEntryByLevel(entries, logrus.ErrorLevel)
				require.NotNil(t, errorEntry)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logger, hook := test.NewNullLogger()
			options := []GrpcAccessLoggerOption{WithGrpcAccessLogger(logger)}
			options = append(options, tt.options...)
			interceptor := UnaryServerInterceptor(options...)
			require.NotNil(t, interceptor)

			resp, err := interceptor(tt.ctx, &emptypb.Empty{}, &grpc.UnaryServerInfo{
				FullMethod: "/test.Service/Method",
			}, tt.handler)

			tt.assert(t, hook.Entries, err, resp)
		})
	}
}

func TestStreamServerInterceptor(t *testing.T) {
	tests := []struct {
		name    string
		options []GrpcAccessLoggerOption
		handler func(srv any, stream grpc.ServerStream) error
		ctx     context.Context
		assert  func(t *testing.T, entries []logrus.Entry, err error)
	}{
		{
			name: "successful call",
			handler: func(srv any, stream grpc.ServerStream) error {
				return nil
			},
			ctx: peer.NewContext(context.Background(), &peer.Peer{
				Addr: &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 1234},
			}),
			assert: func(t *testing.T, entries []logrus.Entry, err error) {
				t.Helper()
				assert.NoError(t, err)
				assert.NotEmpty(t, entries)
			},
		},
		{
			name: "call with error",
			handler: func(srv any, stream grpc.ServerStream) error {
				return status.Error(codes.Internal, "internal error")
			},
			ctx: peer.NewContext(context.Background(), &peer.Peer{
				Addr: &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 1234},
			}),
			assert: func(t *testing.T, entries []logrus.Entry, err error) {
				t.Helper()
				assert.Error(t, err)
				assert.NotEmpty(t, entries)
				errorEntry := findLogEntryByLevel(entries, logrus.ErrorLevel)
				require.NotNil(t, errorEntry)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logger, hook := test.NewNullLogger()
			options := []GrpcAccessLoggerOption{WithGrpcAccessLogger(logger)}
			options = append(options, tt.options...)
			interceptor := StreamServerInterceptor(options...)
			require.NotNil(t, interceptor)

			mockStream := &mockServerStream{ctx: tt.ctx}

			err := interceptor(nil, mockStream, &grpc.StreamServerInfo{
				FullMethod: "/test.Service/StreamMethod",
			}, tt.handler)

			tt.assert(t, hook.Entries, err)
		})
	}
}

func TestInterceptorLogger(t *testing.T) {
	logger, hook := test.NewNullLogger()
	logger.SetLevel(logrus.DebugLevel) // Set level to capture all log levels
	logrusAdapter := logrusAdapter(logger)

	tests := []struct {
		name          string
		level         logging.Level
		msg           string
		fields        []any
		expectedLevel logrus.Level
	}{
		{
			name:          "debug level",
			level:         logging.LevelDebug,
			msg:           "debug message",
			fields:        []any{"key1", "value1"},
			expectedLevel: logrus.DebugLevel,
		},
		{
			name:          "info level",
			level:         logging.LevelInfo,
			msg:           "info message",
			fields:        []any{"key2", "value2"},
			expectedLevel: logrus.InfoLevel,
		},
		{
			name:          "warn level",
			level:         logging.LevelWarn,
			msg:           "warn message",
			fields:        []any{"key3", "value3"},
			expectedLevel: logrus.WarnLevel,
		},
		{
			name:          "error level",
			level:         logging.LevelError,
			msg:           "error message",
			fields:        []any{"key4", "value4"},
			expectedLevel: logrus.ErrorLevel,
		},
		{
			name:          "skip content fields",
			level:         logging.LevelInfo,
			msg:           "test message",
			fields:        []any{"grpc.request.content", "sensitive", "normal", "value"},
			expectedLevel: logrus.InfoLevel,
		},
		{
			name:          "default level for unknown",
			level:         logging.Level(99), // An undefined level
			msg:           "unknown level message",
			fields:        []any{"key", "value"},
			expectedLevel: logrus.InfoLevel,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hook.Reset()
			logrusAdapter.Log(context.Background(), tt.level, tt.msg, tt.fields...)

			require.Len(t, hook.Entries, 1)
			assert.Equal(t, tt.expectedLevel, hook.Entries[0].Level)
			assert.Equal(t, tt.msg, hook.Entries[0].Message)

			// Check fields were properly converted (except content fields).
			for i := 0; i < len(tt.fields); i += 2 {
				if key, ok := tt.fields[i].(string); ok {
					if key != "grpc.request.content" && key != "grpc.response.content" {
						assert.Equal(t, tt.fields[i+1], hook.Entries[0].Data[key])
					} else {
						assert.NotContains(t, hook.Entries[0].Data, key)
					}
				}
			}
		})
	}
}

func TestExtractLabkitFieldsWithMeta(t *testing.T) {
	tests := []struct {
		name       string
		setupCtx   func(context.Context) context.Context
		config     *grpcAccessLoggerConfig
		callMeta   interceptors.CallMeta
		assertions func(*testing.T, map[string]any)
	}{
		{
			name: "with correlation ID",
			setupCtx: func(ctx context.Context) context.Context {
				return correlation.ContextWithCorrelation(ctx, "test-correlation-id")
			},
			config: &grpcAccessLoggerConfig{fields: GrpcCorrelationID},
			assertions: func(t *testing.T, fieldsMap map[string]any) {
				t.Helper()
				assert.Equal(t, "test-correlation-id", fieldsMap[correlation.FieldName])
			},
		},
		{
			name: "with system field",
			setupCtx: func(ctx context.Context) context.Context {
				t.Helper()
				return ctx
			},
			config: &grpcAccessLoggerConfig{fields: GrpcSystem},
			assertions: func(t *testing.T, fieldsMap map[string]any) {
				t.Helper()
				assert.Equal(t, "grpc", fieldsMap["system"])
			},
		},
		{
			name: "with remote IP",
			setupCtx: func(ctx context.Context) context.Context {
				t.Helper()
				return peer.NewContext(ctx, &peer.Peer{
					Addr: &net.TCPAddr{IP: net.ParseIP("192.168.1.1"), Port: 5678},
				})
			},
			config: &grpcAccessLoggerConfig{
				fields: GrpcRemoteIP,
				xffAllowed: func(sip string) bool {
					t.Helper()
					return false
				},
			},
			assertions: func(t *testing.T, fieldsMap map[string]any) {
				t.Helper()
				assert.Equal(t, "192.168.1.1", fieldsMap["remote_ip"])
			},
		},
		{
			name: "with request size",
			setupCtx: func(ctx context.Context) context.Context {
				t.Helper()
				return ctx
			},
			config:   &grpcAccessLoggerConfig{fields: GrpcRequestSize},
			callMeta: interceptors.CallMeta{ReqOrNil: &emptypb.Empty{}},
			assertions: func(t *testing.T, fieldsMap map[string]any) {
				t.Helper()
				assert.Contains(t, fieldsMap, "grpc.request.size")
			},
		},
		{
			name: "with extra fields",
			setupCtx: func(ctx context.Context) context.Context {
				t.Helper()
				return ctx
			},
			config: &grpcAccessLoggerConfig{
				fields: 0, // No default fields
				extraFields: func(ctx context.Context) Fields {
					t.Helper()
					return Fields{"extra1": "value1", "extra2": "value2"}
				},
			},
			assertions: func(t *testing.T, fieldsMap map[string]any) {
				t.Helper()
				assert.Equal(t, "value1", fieldsMap["extra1"])
				assert.Equal(t, "value2", fieldsMap["extra2"])
			},
		},
		{
			name: "with all fields enabled",
			setupCtx: func(ctx context.Context) context.Context {
				t.Helper()
				ctx = correlation.ContextWithCorrelation(ctx, "test-id")
				ctx = peer.NewContext(ctx, &peer.Peer{
					Addr: &net.TCPAddr{IP: net.ParseIP("10.0.0.1"), Port: 8080},
				})
				return ctx
			},
			config: &grpcAccessLoggerConfig{
				fields: GrpcCorrelationID | GrpcSystem | GrpcRemoteIP | GrpcRequestSize,
				xffAllowed: func(sip string) bool {
					t.Helper()
					return false
				},
				extraFields: func(ctx context.Context) Fields {
					t.Helper()
					return Fields{"custom": "field"}
				},
			},
			callMeta: interceptors.CallMeta{ReqOrNil: &emptypb.Empty{}},
			assertions: func(t *testing.T, fieldsMap map[string]any) {
				t.Helper()
				assert.Equal(t, "test-id", fieldsMap[correlation.FieldName])
				assert.Equal(t, "grpc", fieldsMap["system"])
				assert.Equal(t, "10.0.0.1", fieldsMap["remote_ip"])
				assert.Contains(t, fieldsMap, "grpc.request.size")
				assert.Equal(t, "field", fieldsMap["custom"])
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := tt.setupCtx(context.Background())
			fields := extractLabkitFieldsWithMeta(ctx, tt.callMeta, tt.config)
			fieldsMap := convertFieldsToMap(fields)
			tt.assertions(t, fieldsMap)
		})
	}
}

func TestGetGRPCRemoteIP(t *testing.T) {
	tests := []struct {
		name           string
		setupCtx       func(context.Context) context.Context
		config         *grpcAccessLoggerConfig
		expectedIP     string
		assertNonEmpty bool
	}{
		{
			name: "basic IP extraction",
			setupCtx: func(ctx context.Context) context.Context {
				return peer.NewContext(ctx, &peer.Peer{
					Addr: &net.TCPAddr{IP: net.ParseIP("192.168.1.100"), Port: 8080},
				})
			},
			config: &grpcAccessLoggerConfig{
				xffAllowed: func(sip string) bool { return false },
			},
			expectedIP: "192.168.1.100",
		},
		{
			name:     "no peer in context - should not panic",
			setupCtx: func(ctx context.Context) context.Context { return ctx },
			config: &grpcAccessLoggerConfig{
				xffAllowed: func(sip string) bool { return false },
			},
			expectedIP: "",
		},
		{
			name: "xff not allowed",
			setupCtx: func(ctx context.Context) context.Context {
				return peer.NewContext(ctx, &peer.Peer{
					Addr: &net.TCPAddr{IP: net.ParseIP("10.0.0.5"), Port: 3000},
				})
			},
			config: &grpcAccessLoggerConfig{
				xffAllowed: func(sip string) bool { return false },
			},
			expectedIP: "10.0.0.5",
		},
		{
			name: "xff allowed",
			setupCtx: func(ctx context.Context) context.Context {
				return peer.NewContext(ctx, &peer.Peer{
					Addr: &net.TCPAddr{IP: net.ParseIP("10.0.0.1"), Port: 3000},
				})
			},
			config: &grpcAccessLoggerConfig{
				xffAllowed:     func(sip string) bool { return true },
				trustedProxies: []string{"10.0.0.1"},
			},
			assertNonEmpty: true,
		},
		{
			name: "peer with nil address",
			setupCtx: func(ctx context.Context) context.Context {
				return peer.NewContext(ctx, &peer.Peer{Addr: nil})
			},
			config: &grpcAccessLoggerConfig{
				xffAllowed: func(sip string) bool { return false },
			},
			expectedIP: "",
		},
		{
			name: "invalid address format",
			setupCtx: func(ctx context.Context) context.Context {
				return peer.NewContext(ctx, &peer.Peer{
					Addr: &mockAddr{addr: "invalid-address-no-port"},
				})
			},
			config: &grpcAccessLoggerConfig{
				xffAllowed: func(sip string) bool { return false },
			},
			expectedIP: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := tt.setupCtx(context.Background())
			ip := getGRPCRemoteIP(ctx, tt.config)
			if tt.assertNonEmpty {
				assert.NotEmpty(t, ip)
			} else {
				assert.Equal(t, tt.expectedIP, ip)
			}
		})
	}
}

func TestLevelFromCode(t *testing.T) {
	tests := []struct {
		code     codes.Code
		expected logging.Level
	}{
		{codes.OK, logging.LevelInfo},
		{codes.Canceled, logging.LevelWarn},
		{codes.Unknown, logging.LevelError},
		{codes.InvalidArgument, logging.LevelWarn},
		{codes.DeadlineExceeded, logging.LevelWarn},
		{codes.NotFound, logging.LevelWarn},
		{codes.AlreadyExists, logging.LevelWarn},
		{codes.PermissionDenied, logging.LevelWarn},
		{codes.ResourceExhausted, logging.LevelWarn},
		{codes.FailedPrecondition, logging.LevelWarn},
		{codes.Aborted, logging.LevelWarn},
		{codes.OutOfRange, logging.LevelWarn},
		{codes.Unimplemented, logging.LevelWarn},
		{codes.Internal, logging.LevelError},
		{codes.Unavailable, logging.LevelError},
		{codes.DataLoss, logging.LevelError},
		{codes.Unauthenticated, logging.LevelError},
		{codes.Code(999), logging.LevelWarn}, // Unknown code
	}

	for _, tt := range tests {
		t.Run(tt.code.String(), func(t *testing.T) {
			level := levelFromCode(tt.code)
			assert.Equal(t, tt.expected, level)
		})
	}
}

// Integration tests.

func TestIntegration_UnaryInterceptor(t *testing.T) {
	extraFieldsFunc := func(ctx context.Context) Fields {
		return Fields{
			"service": "test-service",
			"version": "1.0.0",
		}
	}

	tests := []struct {
		name           string
		options        []GrpcAccessLoggerOption
		ctx            context.Context
		handler        func(ctx context.Context, req any) (any, error)
		expectedErr    error
		logAssertions  func(*testing.T, []logrus.Entry)
		expectedStatus codes.Code
	}{
		{
			name: "interceptor with all options",
			options: []GrpcAccessLoggerOption{
				WithGrpcExtraFields(extraFieldsFunc),
				WithGrpcFieldsExcluded(GrpcSystem),
				WithGrpcLogEvents(logging.StartCall, logging.FinishCall),
			},
			ctx: correlation.ContextWithCorrelation(
				peer.NewContext(context.Background(), &peer.Peer{
					Addr: &net.TCPAddr{IP: net.ParseIP("172.16.0.1"), Port: 9090},
				}), "integration-test-id"),
			handler: func(ctx context.Context, req any) (any, error) {
				return &emptypb.Empty{}, nil
			},
			logAssertions: func(t *testing.T, entries []logrus.Entry) {
				t.Helper()
				finishEntry := findLogEntry(entries, "finished call")
				require.NotNil(t, finishEntry)
				assert.NotContains(t, finishEntry.Data, "system")
				assert.Contains(t, finishEntry.Data, "service")
				assert.Contains(t, finishEntry.Data, "version")
			},
			expectedStatus: codes.OK,
		},
		{
			name: "error handling",
			ctx: peer.NewContext(context.Background(), &peer.Peer{
				Addr: &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 1234},
			}),
			handler: func(ctx context.Context, req any) (any, error) {
				t.Helper()
				return nil, status.Error(codes.Internal, "internal error")
			},
			expectedErr: status.Error(codes.Internal, "internal error"),
			logAssertions: func(t *testing.T, entries []logrus.Entry) {
				t.Helper()
				errorEntry := findLogEntryByLevel(entries, logrus.ErrorLevel)
				require.NotNil(t, errorEntry)
			},
			expectedStatus: codes.Internal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logger, hook := test.NewNullLogger()
			options := []GrpcAccessLoggerOption{WithGrpcAccessLogger(logger)}
			options = append(options, tt.options...)
			interceptor := UnaryServerInterceptor(options...)

			_, err := interceptor(tt.ctx, &emptypb.Empty{}, &grpc.UnaryServerInfo{
				FullMethod: "/integration.Service/TestMethod",
			}, tt.handler)

			if tt.expectedErr != nil {
				assert.Error(t, err)
				assert.Equal(t, tt.expectedErr, err)
			} else {
				assert.NoError(t, err)
			}

			assert.NotEmpty(t, hook.Entries)
			if tt.logAssertions != nil {
				tt.logAssertions(t, hook.Entries)
			}
		})
	}
}

func findLogEntry(entries []logrus.Entry, msg string) *logrus.Entry {
	for i := range entries {
		if entries[i].Message == msg {
			return &entries[i]
		}
	}
	return nil
}

func findLogEntryByLevel(entries []logrus.Entry, level logrus.Level) *logrus.Entry {
	for i := range entries {
		if entries[i].Level == level {
			return &entries[i]
		}
	}
	return nil
}

// Helper functions.

func convertFieldsToMap(fields []any) map[string]any {
	result := make(map[string]any)
	for i := 0; i < len(fields); i += 2 {
		if i+1 < len(fields) {
			if key, ok := fields[i].(string); ok {
				result[key] = fields[i+1]
			}
		}
	}
	return result
}

// Mock server stream for testing.
type mockServerStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (m *mockServerStream) Context() context.Context {
	return m.ctx
}

func (m *mockServerStream) SendMsg(msg any) error {
	return nil
}

func (m *mockServerStream) RecvMsg(msg any) error {
	return nil
}

// Mock address for testing invalid address formats.
type mockAddr struct {
	addr string
}

func (m *mockAddr) Network() string {
	return "tcp"
}

func (m *mockAddr) String() string {
	return m.addr
}
