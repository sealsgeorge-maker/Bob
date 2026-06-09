package plugin

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"

	"gitlab.com/gitlab-org/fleeting/fleeting/internal/plugin/proto"
	"gitlab.com/gitlab-org/fleeting/fleeting/provider"
)

type fakeInstanceGroup struct {
	provider.InstanceGroup

	suspendSucceeded []string
	suspendErr       error

	resumeSucceeded []string
	resumeErr       error
}

func (f *fakeInstanceGroup) Suspend(_ context.Context, _ []string) ([]string, error) {
	return f.suspendSucceeded, f.suspendErr
}

func (f *fakeInstanceGroup) Resume(_ context.Context, _ []string) ([]string, error) {
	return f.resumeSucceeded, f.resumeErr
}

func newTestGRPCPair(t *testing.T, fake *fakeInstanceGroup) (*instanceGroupGRPCClient, func()) {
	t.Helper()

	const bufSize = 1024 * 1024
	lis := bufconn.Listen(bufSize)

	srv := grpc.NewServer()
	proto.RegisterInstanceGroupServer(srv, &instanceGroupGRPCServer{Impl: fake})

	go func() {
		if err := srv.Serve(lis); err != nil {
			t.Logf("grpc serve stopped: %v", err)
		}
	}()

	dialer := func(context.Context, string) (net.Conn, error) {
		return lis.Dial()
	}

	conn, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(dialer),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("grpc.NewClient: %v", err)
	}

	client := &instanceGroupGRPCClient{client: proto.NewInstanceGroupClient(conn)}

	cleanup := func() {
		conn.Close()
		srv.Stop()
		lis.Close()
	}

	return client, cleanup
}

type grpcRoundTripCase struct {
	name                 string
	pluginSucceeded      []string
	pluginErr            error
	expectedSucceededLen int
	expectedErr          bool
}

func TestInstanceGroupGRPC_Suspend(t *testing.T) {
	cases := []grpcRoundTripCase{
		{
			name:                 "happy path",
			pluginSucceeded:      []string{"a", "b"},
			pluginErr:            nil,
			expectedSucceededLen: 2,
			expectedErr:          false,
		},
		{
			name:                 "partial success",
			pluginSucceeded:      []string{"a", "b"},
			pluginErr:            errors.New("boom"),
			expectedSucceededLen: 2,
			expectedErr:          true,
		},
		{
			name:                 "total failure",
			pluginSucceeded:      nil,
			pluginErr:            errors.New("boom"),
			expectedSucceededLen: 0,
			expectedErr:          true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeInstanceGroup{
				suspendSucceeded: tc.pluginSucceeded,
				suspendErr:       tc.pluginErr,
			}
			client, cleanup := newTestGRPCPair(t, fake)
			defer cleanup()

			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			got, err := client.Suspend(ctx, []string{"a", "b"})

			if tc.expectedErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			require.Len(t, got, tc.expectedSucceededLen)
		})
	}
}

func TestInstanceGroupGRPC_Resume(t *testing.T) {
	cases := []grpcRoundTripCase{
		{
			name:                 "happy path",
			pluginSucceeded:      []string{"a", "b"},
			pluginErr:            nil,
			expectedSucceededLen: 2,
			expectedErr:          false,
		},
		{
			name:                 "partial success",
			pluginSucceeded:      []string{"a", "b"},
			pluginErr:            errors.New("boom"),
			expectedSucceededLen: 2,
			expectedErr:          true,
		},
		{
			name:                 "total failure",
			pluginSucceeded:      nil,
			pluginErr:            errors.New("boom"),
			expectedSucceededLen: 0,
			expectedErr:          true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeInstanceGroup{
				resumeSucceeded: tc.pluginSucceeded,
				resumeErr:       tc.pluginErr,
			}
			client, cleanup := newTestGRPCPair(t, fake)
			defer cleanup()

			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			got, err := client.Resume(ctx, []string{"a", "b"})

			if tc.expectedErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			require.Len(t, got, tc.expectedSucceededLen)
		})
	}
}
