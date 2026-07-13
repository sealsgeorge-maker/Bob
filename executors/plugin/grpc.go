package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"

	"github.com/hashicorp/go-hclog"
	"gitlab.com/gitlab-org/gitlab-runner/common"
	pb "gitlab.com/gitlab-org/gitlab-runner/executors/plugin/proto"
)

type GRPCClient struct {
	client pb.ExecutorClient
}

func (m *GRPCClient) SchemaSpec(ctx context.Context) (*common.RunnerConfig, WorkloadOptions, error) {
	resp, err := m.client.SchemaSpec(ctx, &pb.Empty{})
	if err != nil {
		return nil, nil, err
	}

	// Reconstruct the objects from their bytes representation
	var configSchema common.RunnerConfig
	var workloadSchema WorkloadOptions

	if len(resp.ConfigSchema) > 0 {
		_ = json.Unmarshal(resp.ConfigSchema, &configSchema)
	}
	if len(resp.WorkloadSchema) > 0 {
		_ = json.Unmarshal(resp.WorkloadSchema, &workloadSchema)
	}

	return &configSchema, workloadSchema, nil
}

func (m *GRPCClient) Init(ctx context.Context, logger *slog.Logger, config common.RunnerConfig) error {
	_, err := m.client.Init(ctx, &pb.InitRequest{Config: encodeJSON(config)})
	return err
}

func (m *GRPCClient) Discover(ctx context.Context, cursor uint64, follow bool, fn func(Credentials, uint64) error) error {
	stream, err := m.client.Discover(ctx, &pb.DiscoverRequest{Cursor: cursor, Follow: follow})
	if err != nil {
		return err
	}
	for {
		resp, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if err := fn(decodeCredentials(resp.Credentials), resp.Cursor); err != nil {
			return err
		}
	}
	return nil
}

func (m *GRPCClient) WorkloadOptions(ctx context.Context, meta Spec) (WorkloadOptions, error) {
	resp, err := m.client.WorkloadOptions(ctx, &pb.WorkloadOptionsRequest{Meta: encodeJSON(meta)})
	if err != nil {
		return nil, err
	}
	return decodeWorkloadOptions(resp.Options), nil
}

func (m *GRPCClient) Create(ctx context.Context, credentials Credentials, reservation string, w io.Writer, options WorkloadOptions) error {
	stream, err := m.client.Create(ctx, &pb.CreateRequest{
		Credentials: encodeJSON(credentials),
		Reservation: reservation,
		Options:     encodeJSON(options),
	})
	if err != nil {
		return err
	}
	for {
		resp, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if _, err := w.Write(resp.OutputData); err != nil {
			return err
		}
	}
	return nil
}

func (m *GRPCClient) Delete(ctx context.Context, credentials Credentials) error {
	_, err := m.client.Delete(ctx, &pb.DeleteRequest{Credentials: encodeJSON(credentials)})
	return err
}

func (m *GRPCClient) Connect(ctx context.Context, credentials Credentials) (ExecutionStream, error) {
	stream, err := m.client.Connect(ctx)
	if err != nil {
		return nil, err
	}
	err = stream.Send(&pb.ConnectMessage{
		Payload: &pb.ConnectMessage_Credentials{Credentials: encodeJSON(credentials)},
	})
	if err != nil {
		return nil, err
	}
	return &bidiStreamAdapter{stream: stream}, nil
}

func (m *GRPCClient) Reserve(ctx context.Context) (string, error) {
	resp, err := m.client.Reserve(ctx, &pb.Empty{})
	return resp.GetReservation(), err
}

func (m *GRPCClient) Unreserve(ctx context.Context, reservation string) error {
	_, err := m.client.Unreserve(ctx, &pb.UnreserveRequest{Reservation: reservation})
	return err
}

type GRPCServer struct {
	pb.UnimplementedExecutorServer
	Impl ExecutorPlugin
}

func (s *GRPCServer) SchemaSpec(ctx context.Context, req *pb.Empty) (*pb.SchemaSpecResponse, error) {
	configSchema, workloadSchema, err := s.Impl.SchemaSpec(ctx)
	if err != nil {
		return nil, err
	}

	resp := &pb.SchemaSpecResponse{}
	if configSchema != nil {
		resp.ConfigSchema, _ = json.Marshal(configSchema)
	}
	if workloadSchema != nil {
		resp.WorkloadSchema, _ = json.Marshal(workloadSchema)
	}
	return resp, nil
}

func (s *GRPCServer) Init(ctx context.Context, req *pb.InitRequest) (*pb.Empty, error) {
	hcLogger := hclog.Default()
	pluginLogger := slog.New(&hclogSlogHandler{hcl: hcLogger})
	var config common.RunnerConfig
	serr := json.Unmarshal(req.GetConfig(), &config)
	if serr != nil {
		return nil, serr
	}
	err := s.Impl.Init(ctx, pluginLogger, config)
	return &pb.Empty{}, err
}

func (s *GRPCServer) Discover(req *pb.DiscoverRequest, stream pb.Executor_DiscoverServer) error {
	err := s.Impl.Discover(stream.Context(), req.Cursor, req.Follow, func(creds Credentials, cursor uint64) error {
		return stream.Send(&pb.DiscoverResponse{
			Credentials: encodeJSON(creds),
			Cursor:      cursor,
		})
	})
	return err
}

func (s *GRPCServer) WorkloadOptions(ctx context.Context, req *pb.WorkloadOptionsRequest) (*pb.WorkloadOptionsResponse, error) {
	opts, err := s.Impl.WorkloadOptions(ctx, decodeSpec(req.Meta))
	if err != nil {
		return nil, err
	}
	return &pb.WorkloadOptionsResponse{Options: encodeJSON(opts)}, nil
}

func (s *GRPCServer) Create(req *pb.CreateRequest, stream pb.Executor_CreateServer) error {
	grpcWriter := &streamWriterAdapter{stream: stream}
	return s.Impl.Create(
		stream.Context(),
		decodeCredentials(req.Credentials),
		req.Reservation,
		grpcWriter,
		decodeWorkloadOptions(req.Options),
	)
}

func (s *GRPCServer) Delete(ctx context.Context, req *pb.DeleteRequest) (*pb.Empty, error) {
	err := s.Impl.Delete(ctx, decodeCredentials(req.Credentials))
	return &pb.Empty{}, err
}

func (s *GRPCServer) Connect(stream pb.Executor_ConnectServer) error {
	msg, err := stream.Recv()
	if err != nil {
		return err
	}

	rwc, err := s.Impl.Connect(stream.Context(), decodeCredentials(msg.GetCredentials()))
	if err != nil {
		return err
	}
	defer rwc.Close()

	errChan := make(chan error, 2)
	go pumpPluginToStream(rwc, stream, errChan)
	go pumpStreamToPlugin(stream, rwc, errChan)
	return <-errChan
}

// pumpPluginToStream reads from the plugin execution stream and forwards data to the gRPC client.
func pumpPluginToStream(rwc ExecutionStream, stream pb.Executor_ConnectServer, errChan chan<- error) {
	buf := make([]byte, 4096)
	for {
		n, err := rwc.Read(buf)
		if n > 0 {
			if sendErr := stream.Send(&pb.ConnectMessage{
				Payload: &pb.ConnectMessage_Data{Data: buf[:n]},
			}); sendErr != nil {
				errChan <- sendErr
				return
			}
		}
		if err != nil {
			errChan <- pumpPluginEOF(rwc, stream, err)
			return
		}
	}
}

// pumpPluginEOF handles EOF from the plugin by sending the exit code, or returns the error.
func pumpPluginEOF(rwc ExecutionStream, stream pb.Executor_ConnectServer, err error) error {
	if !errors.Is(err, io.EOF) {
		return err
	}
	_ = stream.Send(&pb.ConnectMessage{
		Payload: &pb.ConnectMessage_ExitCode{ExitCode: int32(rwc.ExitCode())},
	})
	return nil
}

// pumpStreamToPlugin reads from the gRPC client and forwards data to the plugin execution stream.
func pumpStreamToPlugin(stream pb.Executor_ConnectServer, rwc ExecutionStream, errChan chan<- error) {
	for {
		msg, err := stream.Recv()
		if err != nil {
			if errors.Is(err, io.EOF) {
				errChan <- nil
			} else {
				errChan <- err
			}
			return
		}
		if data := msg.GetData(); len(data) > 0 {
			if _, writeErr := rwc.Write(data); writeErr != nil {
				errChan <- writeErr
				return
			}
		}
	}
}

func (s *GRPCServer) Reserve(ctx context.Context, req *pb.Empty) (*pb.ReserveResponse, error) {
	res, err := s.Impl.Reserve(ctx)
	if err != nil {
		return nil, err
	}
	return &pb.ReserveResponse{Reservation: res}, nil
}

func (s *GRPCServer) Unreserve(ctx context.Context, req *pb.UnreserveRequest) (*pb.Empty, error) {
	err := s.Impl.Unreserve(ctx, req.Reservation)
	return &pb.Empty{}, err
}

type streamWriterAdapter struct {
	stream pb.Executor_CreateServer
}

func (s *streamWriterAdapter) Write(p []byte) (n int, err error) {
	err = s.stream.Send(&pb.CreateResponse{OutputData: p})
	if err != nil {
		return 0, err
	}
	return len(p), nil
}

type bidiStreamAdapter struct {
	stream   pb.Executor_ConnectClient
	exitCode int
}

func (b *bidiStreamAdapter) Read(p []byte) (n int, err error) {
	msg, err := b.stream.Recv()
	if err != nil {
		return 0, err
	}
	switch payload := msg.Payload.(type) {
	case *pb.ConnectMessage_Data:
		return copy(p, payload.Data), nil
	case *pb.ConnectMessage_ExitCode:
		b.exitCode = int(payload.ExitCode)
		return 0, io.EOF
	default:
		return 0, nil
	}
}

func (b *bidiStreamAdapter) Write(p []byte) (n int, err error) {
	err = b.stream.Send(&pb.ConnectMessage{
		Payload: &pb.ConnectMessage_Data{Data: p},
	})
	return len(p), err
}

func (b *bidiStreamAdapter) Close() error  { return b.stream.CloseSend() }
func (b *bidiStreamAdapter) ExitCode() int { return b.exitCode }

func encodeJSON(v interface{}) []byte {
	b, _ := json.Marshal(v)
	return b
}

func decodeCredentials(b []byte) Credentials {
	var c Credentials
	if len(b) > 0 {
		_ = json.Unmarshal(b, &c)
	}
	return c
}

func decodeSpec(b []byte) Spec {
	var s Spec
	if len(b) > 0 {
		_ = json.Unmarshal(b, &s)
	}
	return s
}

func decodeWorkloadOptions(b []byte) WorkloadOptions {
	var w WorkloadOptions
	if len(b) > 0 {
		_ = json.Unmarshal(b, &w)
	}
	return w
}
