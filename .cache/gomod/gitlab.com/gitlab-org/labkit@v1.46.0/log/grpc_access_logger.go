package log

import (
	"context"
	"net"

	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors"
	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/logging"
	"github.com/sirupsen/logrus"
	"gitlab.com/gitlab-org/labkit/correlation"
	"gitlab.com/gitlab-org/labkit/remoteip"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/peer"
	"google.golang.org/protobuf/proto"
)

func UnaryServerInterceptor(opts ...GrpcAccessLoggerOption) grpc.UnaryServerInterceptor {
	config := applyGrpcAccessLoggerOptions(opts)

	return logging.UnaryServerInterceptor(
		logrusAdapter(config.logger),
		logging.WithLogOnEvents(config.logEvents...),
		logging.WithFieldsFromContextAndCallMeta(func(ctx context.Context, callMeta interceptors.CallMeta) logging.Fields {
			return extractLabkitFieldsWithMeta(ctx, callMeta, &config)
		}),
		logging.WithLevels(levelFromCode),
		logging.WithDisableLoggingFields(config.disableGrpcLogFields...),
	)
}

func StreamServerInterceptor(opts ...GrpcAccessLoggerOption) grpc.StreamServerInterceptor {
	config := applyGrpcAccessLoggerOptions(opts)

	return logging.StreamServerInterceptor(
		logrusAdapter(config.logger),
		logging.WithLogOnEvents(config.logEvents...),
		logging.WithFieldsFromContextAndCallMeta(func(ctx context.Context, callMeta interceptors.CallMeta) logging.Fields {
			return extractLabkitFieldsWithMeta(ctx, callMeta, &config)
		}),
		logging.WithLevels(levelFromCode),
		logging.WithDisableLoggingFields(config.disableGrpcLogFields...),
	)
}

func logrusAdapter(l *logrus.Logger) logging.Logger {
	return logging.LoggerFunc(func(ctx context.Context, lvl logging.Level, msg string, fields ...any) {
		logrusFields := make(logrus.Fields)

		// Convert fields to logrus format.
		i := logging.Fields(fields).Iterator()
		for i.Next() {
			k, v := i.At()
			// Skip content fields to avoid logging actual payloads.
			if k == "grpc.request.content" || k == "grpc.response.content" {
				continue
			}
			logrusFields[k] = v
		}

		// Convert logging.Level to logrus.Level.
		var logrusLevel logrus.Level
		switch lvl {
		case logging.LevelDebug:
			logrusLevel = logrus.DebugLevel
		case logging.LevelInfo:
			logrusLevel = logrus.InfoLevel
		case logging.LevelWarn:
			logrusLevel = logrus.WarnLevel
		case logging.LevelError:
			logrusLevel = logrus.ErrorLevel
		default:
			logrusLevel = logrus.InfoLevel
		}

		l.WithFields(logrusFields).Log(logrusLevel, msg)
	})
}

func extractLabkitFieldsWithMeta(ctx context.Context, callMeta interceptors.CallMeta, config *grpcAccessLoggerConfig) logging.Fields {
	var fields []any
	fieldsBitMask := config.fields

	if fieldsBitMask&GrpcCorrelationID != 0 {
		if corrID := correlation.ExtractFromContext(ctx); corrID != "" {
			fields = append(fields, correlation.FieldName, corrID)
		}
	}

	if fieldsBitMask&GrpcSystem != 0 {
		fields = append(fields, "system", "grpc")
	}

	if fieldsBitMask&GrpcRemoteIP != 0 {
		fields = append(fields, "remote_ip", getGRPCRemoteIP(ctx, config))
	}

	if fieldsBitMask&GrpcRequestSize != 0 {
		if callMeta.ReqOrNil != nil {
			if msg, ok := callMeta.ReqOrNil.(proto.Message); ok {
				fields = append(fields, "grpc.request.size", proto.Size(msg))
			}
		}
	}

	if config.extraFields != nil {
		if extraFields := config.extraFields(ctx); extraFields != nil {
			for k, v := range extraFields {
				fields = append(fields, k, v)
			}
		}
	}

	return fields
}

func getGRPCRemoteIP(ctx context.Context, config *grpcAccessLoggerConfig) string {
	p, _ := peer.FromContext(ctx)
	if p == nil || p.Addr == nil {
		return ""
	}
	sip, _, err := net.SplitHostPort(p.Addr.String())
	if err != nil || sip == "" {
		return ""
	}

	if !config.xffAllowed(sip) {
		return sip
	}

	parser := remoteip.NewGRPCRemoteIPParser(config.trustedProxies)
	remoteIP, err := parser.GetIP(ctx)
	if err == nil {
		return remoteIP
	}

	return sip
}

func levelFromCode(c codes.Code) logging.Level {
	switch c {
	case codes.OK:
		return logging.LevelInfo
	case codes.Canceled, codes.InvalidArgument, codes.DeadlineExceeded,
		codes.NotFound, codes.AlreadyExists, codes.PermissionDenied,
		codes.ResourceExhausted, codes.FailedPrecondition, codes.Aborted,
		codes.OutOfRange, codes.Unimplemented:
		return logging.LevelWarn
	case codes.Unknown, codes.Internal, codes.Unavailable,
		codes.DataLoss, codes.Unauthenticated:
		return logging.LevelError
	default:
		return logging.LevelWarn
	}
}
