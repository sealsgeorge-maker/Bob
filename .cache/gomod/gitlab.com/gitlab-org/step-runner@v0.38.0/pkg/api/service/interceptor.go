package service

import (
	"context"
	"fmt"
	"runtime/debug"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ErrorOnPanic returns grpc.ServerOption values that wire up panic recovery interceptors.
func ErrorOnPanic() []grpc.ServerOption {
	return []grpc.ServerOption{
		grpc.ChainUnaryInterceptor(unaryPanicRecovery),
		grpc.ChainStreamInterceptor(streamPanicRecovery),
	}
}

// unaryPanicRecovery recovers panics from unary gRPC handlers and returns codes.Internal with the stack trace.
func unaryPanicRecovery(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
	defer func() {
		r := recover()
		if r == nil {
			return
		}

		err = &PanicError{Method: info.FullMethod, Value: r, Stack: debug.Stack()}
	}()
	return handler(ctx, req)
}

// streamPanicRecovery recovers panics from streaming gRPC handlers and returns codes.Internal with the stack trace.
func streamPanicRecovery(srv any, stream grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) (err error) {
	defer func() {
		r := recover()
		if r == nil {
			return
		}

		err = &PanicError{Method: info.FullMethod, Value: r, Stack: debug.Stack()}
	}()
	return handler(srv, stream)
}

// PanicError represents a recovered panic with its stack trace.
type PanicError struct {
	Method string
	Value  any
	Stack  []byte
}

func (e *PanicError) Error() string {
	return fmt.Sprintf("panic in %s: %v\n%s", e.Method, e.Value, e.Stack)
}

// GRPCStatus returns a gRPC status so the error is transmitted as codes.Internal over the wire.
func (e *PanicError) GRPCStatus() *status.Status {
	return status.New(codes.Internal, e.Error())
}
