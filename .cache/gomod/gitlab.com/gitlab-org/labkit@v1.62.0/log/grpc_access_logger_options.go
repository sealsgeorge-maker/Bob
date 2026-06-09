package log

import (
	"context"

	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/logging"
	"github.com/sirupsen/logrus"
)

// GrpcExtraFieldsGeneratorFunc allows extra fields to be included in the access log.
type GrpcExtraFieldsGeneratorFunc func(ctx context.Context) Fields

// grpcAccessLoggerConfig holds the configuration for gRPC access logging.
type grpcAccessLoggerConfig struct {
	logger               *logrus.Logger
	extraFields          GrpcExtraFieldsGeneratorFunc
	fields               GrpcAccessLogField
	logEvents            []logging.LoggableEvent
	xffAllowed           XFFAllowedFunc
	trustedProxies       []string
	disableGrpcLogFields []string
}

// GrpcAccessLoggerOption configures the gRPC access logger.
type GrpcAccessLoggerOption func(*grpcAccessLoggerConfig)

func applyGrpcAccessLoggerOptions(opts []GrpcAccessLoggerOption) grpcAccessLoggerConfig {
	config := grpcAccessLoggerConfig{
		logger:      logger,
		extraFields: nil,
		fields:      defaultGrpcEnabledFields,
		logEvents:   []logging.LoggableEvent{logging.FinishCall},
		xffAllowed:  func(sip string) bool { return true },
	}

	for _, opt := range opts {
		opt(&config)
	}

	return config
}

// WithGrpcExtraFields allows extra fields to be added to the access log.
func WithGrpcExtraFields(f GrpcExtraFieldsGeneratorFunc) GrpcAccessLoggerOption {
	return func(config *grpcAccessLoggerConfig) {
		config.extraFields = f
	}
}

// WithGrpcFieldsExcluded excludes specific fields from the access log.
func WithGrpcFieldsExcluded(fields GrpcAccessLogField) GrpcAccessLoggerOption {
	return func(config *grpcAccessLoggerConfig) {
		config.fields &^= fields

		fieldMap := map[GrpcAccessLogField]string{
			GrpcSystem:  "system",
			GrpcService: "grpc.service",
			GrpcMethod:  "grpc.method",
		}

		for field, key := range fieldMap {
			if fields&field != 0 {
				config.disableGrpcLogFields = append(config.disableGrpcLogFields, key)
			}
		}
	}
}

// WithGrpcAccessLogger sets a custom logger for the access logger.
func WithGrpcAccessLogger(logger *logrus.Logger) GrpcAccessLoggerOption {
	return func(config *grpcAccessLoggerConfig) {
		config.logger = logger
	}
}

// WithGrpcLogEvents controls when to log (start, finish, or both).
func WithGrpcLogEvents(events ...logging.LoggableEvent) GrpcAccessLoggerOption {
	return func(config *grpcAccessLoggerConfig) {
		config.logEvents = events
	}
}

// WithGrpcXFFAllowed decides whether to trust X-Forwarded-For headers.
func WithGrpcXFFAllowed(xffAllowed XFFAllowedFunc) GrpcAccessLoggerOption {
	return func(config *grpcAccessLoggerConfig) {
		config.xffAllowed = xffAllowed
	}
}

// WithGrpcTrustedProxies decides which X-Forwarded-For are trusted proxies.
func WithGrpcTrustedProxies(trustedProxies []string) GrpcAccessLoggerOption {
	return func(config *grpcAccessLoggerConfig) {
		config.trustedProxies = trustedProxies
	}
}
