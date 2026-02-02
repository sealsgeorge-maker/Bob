package steps

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	"gitlab.com/gitlab-org/step-runner/pkg/api/client"
	"gitlab.com/gitlab-org/step-runner/pkg/api/client/extended"
	"gitlab.com/gitlab-org/step-runner/schema/v1"
)

type Connector interface {
	Connect(ctx context.Context) (io.ReadWriteCloser, error)
}

type JobInfo struct {
	ID         int64
	ProjectDir string
	Variables  spec.Variables
}

type ClientStatusError struct {
	Status client.Status
	Err    error
}

func (cserr *ClientStatusError) Error() string {
	return cserr.Err.Error()
}

func (cserr *ClientStatusError) Is(err error) bool {
	cserr2, ok := err.(*ClientStatusError)
	if !ok {
		return false
	}

	return cserr.Status.State == cserr2.Status.State
}

func (cserr *ClientStatusError) Unwrap() error {
	return cserr.Err
}

func Execute(ctx context.Context, connector Connector, jobInfo JobInfo, steps []schema.Step, trace io.Writer) error {
	dialer := &stdioDialer{connector: connector}
	c, err := extended.New(dialer)
	if err != nil {
		return fmt.Errorf("creating steps client: %w", err)
	}
	//nolint:errcheck
	defer c.CloseConn()

	request, err := NewRequest(jobInfo, steps)
	if err != nil {
		return fmt.Errorf("creating steps request: %w", err)
	}

	trace.Write([]byte(fmt.Sprintf("DEBUG: RunRequest has %d platform services\n", len(request.PlatformServices))))
	for _, ps := range request.PlatformServices {
		trace.Write([]byte(fmt.Sprintf("DEBUG: Platform service: %s at %s\n", ps.Name, ps.SocketPath)))
	}

	// Check if platform services are requested
	if len(request.PlatformServices) > 0 {
		trace.Write([]byte("DEBUG: Establishing HandleServiceCalls stream\n"))

		// Create context with job ID in metadata
		md := metadata.New(map[string]string{
			"job-id": request.Id,
		})
		streamCtx := metadata.NewOutgoingContext(ctx, md)

		trace.Write([]byte(fmt.Sprintf("DEBUG: Sending metadata with job-id: %s\n", request.Id)))

		// Establish bidirectional stream for platform services with metadata
		stream, err := c.StepRunnerClient.HandleServiceCalls(streamCtx)
		if err != nil {
			return fmt.Errorf("establishing service calls stream: %w", err)
		}

		trace.Write([]byte(fmt.Sprintf("DEBUG: Stream established for job %s\n", request.Id)))

		// Create and start service call handler
		handler := NewServiceCallHandler(stream)

		// Register job creation handler
		jobCreationHandler, err := NewJobCreationHandler()
		if err != nil {
			return fmt.Errorf("creating job creation handler: %w", err)
		}
		handler.RegisterHandler("job_creation", jobCreationHandler)

		// Register signing handler
		signingHandler, err := NewSigningHandler()
		if err != nil {
			return fmt.Errorf("creating signing handler: %w", err)
		}
		handler.RegisterHandler("signing", signingHandler)

		// Start handler in background
		go func() {
			if err := handler.Start(ctx); err != nil {
				trace.Write([]byte(fmt.Sprintf("Service handler error: %v\n", err)))
			}
		}()

		trace.Write([]byte("DEBUG: Service handler started\n"))
	}

	out := extended.FollowOutput{Logs: trace}

	status, err := c.RunAndFollow(ctx, request, &out)
	if err != nil {
		return fmt.Errorf("executing steps request: %w", err)
	}

	if status.State == client.StateSuccess {
		return nil
	}

	return &ClientStatusError{Status: status, Err: errors.New(status.Message)}
}

type stdioDialer struct {
	connector Connector
}

func (d *stdioDialer) Dial() (*grpc.ClientConn, error) {
	return grpc.NewClient("unix:step-runner",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			rwc, err := d.connector.Connect(ctx)
			if err != nil {
				return nil, err
			}

			return &stdioConn{rwc}, nil
		}),
	)
}

type stdioConn struct {
	io.ReadWriteCloser
}

func (conn *stdioConn) Close() error {
	return conn.ReadWriteCloser.Close()
}

func (*stdioConn) LocalAddr() net.Addr                { return addr{} }
func (*stdioConn) RemoteAddr() net.Addr               { return addr{} }
func (*stdioConn) SetDeadline(t time.Time) error      { return fmt.Errorf("unsupported") }
func (*stdioConn) SetReadDeadline(t time.Time) error  { return fmt.Errorf("unsupported") }
func (*stdioConn) SetWriteDeadline(t time.Time) error { return fmt.Errorf("unsupported") }

type addr struct{}

func (addr) Network() string { return "stdio.Conn" }
func (addr) String() string  { return "stdio.Conn" }
