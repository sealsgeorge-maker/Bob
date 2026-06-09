package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	service "gitlab.com/gitlab-org/step-runner/pkg/api/service"
	"gitlab.com/gitlab-org/step-runner/proto"
)

var unaryInfo = &grpc.UnaryServerInfo{FullMethod: "/test.Service/Method"}

func Test_UnaryPanicRecovery_PanicReturnsInternal(t *testing.T) {
	handler := func(ctx context.Context, req any) (any, error) {
		panic("something went wrong")
	}

	_, err := service.UnaryPanicRecovery(context.Background(), nil, unaryInfo, handler)

	require.Error(t, err)
	assert.Equal(t, codes.Internal, status.Code(err))

	var panicErr *service.PanicError
	require.ErrorAs(t, err, &panicErr)
	assert.Equal(t, "/test.Service/Method", panicErr.Method)
	assert.Equal(t, "something went wrong", panicErr.Value)
	assert.NotEmpty(t, panicErr.Stack)
}

func Test_UnaryPanicRecovery_NoPanicPassesThrough(t *testing.T) {
	want := &proto.RunResponse{}
	handler := func(ctx context.Context, req any) (any, error) {
		return want, nil
	}

	got, err := service.UnaryPanicRecovery(context.Background(), nil, unaryInfo, handler)

	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func Test_UnaryPanicRecovery_HandlerErrorPassesThrough(t *testing.T) {
	wantErr := errors.New("handler error")
	handler := func(ctx context.Context, req any) (any, error) {
		return nil, wantErr
	}

	_, err := service.UnaryPanicRecovery(context.Background(), nil, unaryInfo, handler)

	assert.Equal(t, wantErr, err)
}

func Test_StreamPanicRecovery_PanicReturnsInternal(t *testing.T) {
	handler := func(srv any, stream grpc.ServerStream) error {
		panic("stream panic")
	}

	err := service.StreamPanicRecovery(nil, nil, &grpc.StreamServerInfo{FullMethod: "/test.Service/Stream"}, handler)

	require.Error(t, err)
	assert.Equal(t, codes.Internal, status.Code(err))

	var panicErr *service.PanicError
	require.ErrorAs(t, err, &panicErr)
	assert.Equal(t, "/test.Service/Stream", panicErr.Method)
	assert.Equal(t, "stream panic", panicErr.Value)
	assert.NotEmpty(t, panicErr.Stack)
}

func Test_StreamPanicRecovery_NoPanicPassesThrough(t *testing.T) {
	handler := func(srv any, stream grpc.ServerStream) error {
		return nil
	}

	err := service.StreamPanicRecovery(nil, nil, &grpc.StreamServerInfo{FullMethod: "/test.Service/Stream"}, handler)

	assert.NoError(t, err)
}

func Test_StreamPanicRecovery_HandlerErrorPassesThrough(t *testing.T) {
	wantErr := errors.New("stream error")
	handler := func(srv any, stream grpc.ServerStream) error {
		return wantErr
	}

	err := service.StreamPanicRecovery(nil, nil, &grpc.StreamServerInfo{FullMethod: "/test.Service/Stream"}, handler)

	assert.Equal(t, wantErr, err)
}
