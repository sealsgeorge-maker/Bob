package exec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path"
	"strconv"
	time "time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/pkg/stdcopy"
	"github.com/sirupsen/logrus"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"gitlab.com/gitlab-org/gitlab-runner/executors/docker/internal/wait"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/docker"
	steps_api "gitlab.com/gitlab-org/step-runner/pkg/service"
	"gitlab.com/gitlab-org/step-runner/proto"
)

// conn is an interface wrapper used to generate mocks that are next used for tests
// nolint:deadcode
//
//go:generate mockery --name=conn --inpackage
type conn interface {
	net.Conn
}

// reader is an interface wrapper used to generate mocks that are next used for tests
// nolint:deadcode
//
//go:generate mockery --name=reader --inpackage
type reader interface {
	io.Reader
}

type IOStreams struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
}

//go:generate mockery --name=Docker --inpackage
type Docker interface {
	Exec(ctx context.Context, containerID string, streams IOStreams, gracefulExitFunc wait.GracefulExitFunc) error
}

// NewDocker returns a client for starting a new container and running a
// command inside of it.
//
// The context passed is used to wait for any created container to stop. This
// is likely an executor's context. This means that waits to stop are only ever
// canceled should the job be aborted (either manually, or by exceeding the
// build time).
func NewDocker(ctx context.Context, c docker.Client, waiter wait.KillWaiter, logger logrus.FieldLogger) Docker {
	return &defaultDocker{
		ctx:    ctx,
		c:      c,
		waiter: waiter,
		logger: logger,
	}
}

type defaultDocker struct {
	ctx    context.Context
	c      docker.Client
	waiter wait.KillWaiter
	logger logrus.FieldLogger
}

//nolint:funlen
func (d *defaultDocker) Exec(ctx context.Context, containerID string, streams IOStreams, gracefulExitFunc wait.GracefulExitFunc) error {
	d.logger.Debugln("Attaching to container", containerID, "...")

	hijacked, err := d.c.ContainerAttach(ctx, containerID, attachOptions())
	if err != nil {
		return err
	}
	defer hijacked.Close()

	d.logger.Debugln("Starting container", containerID, "...")
	err = d.c.ContainerStart(ctx, containerID, types.ContainerStartOptions{})
	if err != nil {
		return err
	}

	// stdout/stdin error channels, buffered intentionally so that if select{}
	// below exits, the go routines don't block forever upon container exit.
	stdoutErrCh := make(chan error, 1)
	stdinErrCh := make(chan error, 1)

	// Copy any output to the build trace
	go func() {
		_, errCopy := stdcopy.StdCopy(streams.Stdout, streams.Stderr, hijacked.Reader)

		// this goroutine can continue even whilst StopKillWait is in flight,
		// allowing a graceful stop. If reading stdout returns, we must close
		// attached connection, otherwise kills can be interfered with and
		// block indefinitely.
		hijacked.Close()

		stdoutErrCh <- errCopy
	}()

	// Write the input to the container and close its STDIN to get it to finish
	go func() {
		_, errCopy := io.Copy(hijacked.Conn, streams.Stdin)
		_ = hijacked.CloseWrite()
		if errCopy != nil {
			stdinErrCh <- errCopy
		}
	}()

	// Wait until either:
	// - the job is aborted/cancelled/deadline exceeded
	// - stdin has an error
	// - stdout returns an error or nil, indicating the stream has ended and
	//   the container has exited
	select {
	case <-ctx.Done():
		err = errors.New("aborted")
	case err = <-stdinErrCh:
	case err = <-stdoutErrCh:
	}

	if err != nil {
		d.logger.Debugln("Container", containerID, "finished with", err)
	}

	// Try to gracefully stop, then kill and wait for the exit.
	// Containers are stopped so that they can be reused by the job.
	//
	// It's very likely that at this point, the context passed to Exec has
	// been cancelled, so is unable to be used. Instead, we use the context
	// passed to NewDocker.
	return d.waiter.StopKillWait(d.ctx, containerID, nil, gracefulExitFunc)
}

func attachOptions() types.ContainerAttachOptions {
	return types.ContainerAttachOptions{
		Stream: true,
		Stdin:  true,
		Stdout: true,
		Stderr: true,
	}
}

type stepsDocker struct {
	ctx      context.Context
	client   docker.Client
	waiter   wait.KillWaiter
	logger   logrus.FieldLogger
	jobID    string
	steps    []*proto.Step
	buildDir string
}

func NewStepsDocker(ctx context.Context, client docker.Client, waiter wait.KillWaiter, logger logrus.FieldLogger,
	jobID int64, steps []*proto.Step, buildDir string,
) Docker {
	return &stepsDocker{
		ctx:      ctx,
		client:   client,
		waiter:   waiter,
		logger:   logger,
		steps:    steps,
		jobID:    strconv.FormatInt(jobID, 10),
		buildDir: buildDir,
	}
}

func (sd *stepsDocker) Exec(ctx context.Context, containerID string, streams IOStreams, gracefulExitFunc wait.GracefulExitFunc) error {
	sd.logger.Debugln("Executing steps on container", containerID, "...")

	sd.logger.Debugln("Starting container", containerID, "...")
	err := sd.client.ContainerStart(ctx, containerID, types.ContainerStartOptions{})
	if err != nil {
		return err
	}

	sd.sendSteps(ctx, containerID, streams)

	return sd.waiter.StopKillWait(sd.ctx, containerID, nil, gracefulExitFunc)
}

func (sd *stepsDocker) sendSteps(ctx context.Context, container string, streams IOStreams) error {
	conn, err := sd.GetStepRunnerConn(container)
	if err != nil {
		return err
	}
	defer conn.Close()

	client, err := steps_api.NewClientWithConn(conn)
	if err != nil {
		return err
	}

	stdoutC := make(chan []byte)
	stderrC := make(chan []byte)
	stepResultC := make(chan *proto.StepResult)
	defer close(stdoutC)
	defer close(stderrC)
	defer close(stepResultC)

	out := steps_api.Output{
		Stdout:     stdoutC,
		Stderr:     stderrC,
		StepResult: stepResultC, // this is how we ignore one of the result streams
	}

	go func() {
		for {
			select {
			case stream, ok := <-stdoutC:
				if !ok {
					return
				}
				streams.Stdout.Write(stream)
			case stream, ok := <-stderrC:
				if !ok {
					return
				}
				streams.Stderr.Write(stream)
			case stepResult, ok := <-stepResultC:
				if !ok {
					return
				}
				sd.writeStepResult([]*proto.StepResult{stepResult})
			}
		}
	}()

	return client.RunAndFollow(ctx, sd.jobID, sd.buildDir, sd.steps, &out)
}

func (sd *stepsDocker) writeStepResult(result []*proto.StepResult) error {
	bytes, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return fmt.Errorf("error marshaling step results: %w", err)
	}
	outputFile := path.Join(sd.buildDir, "step-results.json")
	err = os.WriteFile(outputFile, bytes, 0640)
	if err != nil {
		return fmt.Errorf("writing step results to %v: %w", outputFile, err)
	}
	log.Printf("trace written to %v\n", outputFile)
	return nil
}

func (sd *stepsDocker) GetStepRunnerConn(name string) (*grpc.ClientConn, error) {
	dialer := func(stdin io.Reader, stdout io.Writer) (func(context.Context) error, error) {
		return func(ctx context.Context) error {
			return sd.ExecContainer(ctx, name, stdin, stdout)
		}, nil
	}

	ctxDialer := func(ctx context.Context, _ string) (net.Conn, error) {
		return ProxyDialer(ctx, dialer)
	}

	conn, err := grpc.Dial("stdin/stdout",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(ctxDialer))
	if err != nil {
		return nil, err
	}

	return conn, nil
}

func (sd *stepsDocker) ExecContainer(ctx context.Context, containerName string, stdin io.Reader, stdout io.Writer) error {
	resp, err := sd.client.ContainerExecCreate(ctx, containerName, types.ExecConfig{
		Cmd:          []string{"/step-runner", "proxy"},
		AttachStdin:  true,
		AttachStderr: true,
		AttachStdout: true,
	})
	if err != nil {
		return err
	}

	hijacked, err := sd.client.ContainerExecAttach(ctx, resp.ID, types.ExecStartCheck{})
	if err != nil {
		return err
	}
	defer hijacked.Close()

	log.Println("connected to container", containerName)

	var group errgroup.Group

	group.Go(func() error {
		defer hijacked.CloseWrite()

		_, err := io.Copy(hijacked.Conn, stdin)
		if err != nil {
			return err
		}

		return hijacked.CloseWrite()
	})

	group.Go(func() error {
		defer hijacked.Close()
		_, err = stdcopy.StdCopy(stdout, os.Stderr, hijacked.Reader)
		return err
	})

	return group.Wait()
}

type DialerFunc func(io.Reader, io.Writer) (func(context.Context) error, error)

// ProxyDialer dials and provides a io.Reader and io.Writer to dialerFn and returns
// a connected net.Conn implementation.
//
// It can be used to connect code expecting a net.Conn with code expecting an
// io.Reader and io.Writer.
func ProxyDialer(ctx context.Context, dialerFn DialerFunc) (net.Conn, error) {
	connReader, w := io.Pipe()
	r, connWriter := io.Pipe()

	dial, err := dialerFn(r, w)
	if err != nil {
		return nil, err
	}

	go func() {
		err := dial(ctx)
		if err != nil {
			err = fmt.Errorf("taskrunner client dialer: %w", err)
			r.CloseWithError(err)
			w.CloseWithError(err)
		}
	}()

	return &rwConn{WriteCloser: connWriter, Reader: connReader}, nil
}

type rwConn struct {
	io.WriteCloser
	io.Reader
}

func (conn *rwConn) Close() error {
	conn.WriteCloser.Close()
	return nil
}

func (*rwConn) LocalAddr() net.Addr                { return addr{} }
func (*rwConn) RemoteAddr() net.Addr               { return addr{} }
func (*rwConn) SetDeadline(t time.Time) error      { return fmt.Errorf("unsupported") }
func (*rwConn) SetReadDeadline(t time.Time) error  { return fmt.Errorf("unsupported") }
func (*rwConn) SetWriteDeadline(t time.Time) error { return fmt.Errorf("unsupported") }

type addr struct{}

func (addr) Network() string { return "nc.Conn" }
func (addr) String() string  { return "nc.Conn" }
