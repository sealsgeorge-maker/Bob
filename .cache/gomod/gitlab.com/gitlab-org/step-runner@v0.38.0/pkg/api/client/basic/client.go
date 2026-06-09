// package basic implements a low-level client for the step-runner gRPC service with a (more or less) 1:1 mapping to
// the raw gRPC API. It abstracts all proto types except for StepResult. Use this API if you want full control over
// every stage of running, following and closing a job.
package basic

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/durationpb"

	"gitlab.com/gitlab-org/step-runner/pkg/api"
	"gitlab.com/gitlab-org/step-runner/pkg/api/client"
	"gitlab.com/gitlab-org/step-runner/proto"
)

type (
	StepResultWriter interface {
		Write(*proto.StepResult) error
	}

	StepRunnerClient struct {
		client proto.StepRunnerClient
	}
)

func toProto(r *client.RunRequest) (*proto.RunRequest, error) {
	rr := proto.RunRequest{
		Id:      r.Id,
		WorkDir: r.WorkDir,
		Env:     r.Env,
		Steps:   r.Steps,
		Job: &proto.Job{
			BuildDir:            r.WorkDir,
			Timeout:             durationpb.New(api.DefaultJobTimeout),
			GracefulExitTimeout: durationpb.New(api.DefaultGracefulExitTimeout),
		},
	}

	if r.Timeout != nil {
		if *r.Timeout <= 0 {
			return nil, fmt.Errorf("invalid job timeout %s: must be greater than 0", *r.Timeout)
		}
		rr.Job.Timeout = durationpb.New(*r.Timeout)
	}

	if r.GracefulExitTimeout != nil {
		if *r.GracefulExitTimeout <= 0 {
			return nil, fmt.Errorf("invalid graceful exit timeout %s: must be greater than 0", *r.GracefulExitTimeout)
		}
		rr.Job.GracefulExitTimeout = durationpb.New(*r.GracefulExitTimeout)
	}

	if len(r.Variables) != 0 {
		for _, v := range r.Variables {
			rr.Job.Variables = append(rr.Job.Variables, &proto.Variable{
				Key:    v.Key,
				Value:  v.Value,
				File:   v.File,
				Masked: v.Masked,
			})
		}
	}

	return &rr, nil
}

func fromProto(statuses []*proto.Status) []client.Status {
	fromProto := func(st *proto.Status) client.Status {
		res := client.Status{
			Id:        st.Id,
			State:     client.State(st.Status),
			StartTime: st.StartTime.AsTime(),
		}
		if st.EndTime != nil {
			res.EndTime = st.EndTime.AsTime()
		}
		if st.Error != nil {
			res.Message = st.Error.Message
			res.ErrorKind = client.ErrorKind(st.Error.Kind)
		}
		return res
	}

	result := make([]client.Status, 0, len(statuses))
	for _, j := range statuses {
		result = append(result, fromProto(j))
	}
	return result
}

func New(conn *grpc.ClientConn) *StepRunnerClient {
	return &StepRunnerClient{
		client: proto.NewStepRunnerClient(conn),
	}
}

// The Run request only initiates the job run so it should be fast ONCE the client has connected to the server. This
// timeout includes connection attempt(s).
const waitForReadyTimeout = 5 * time.Second

// Run initiates the job defined in runRequest on the connected step-runner service.
func (c *StepRunnerClient) Run(ctx context.Context, runRequest *client.RunRequest) error {
	// TODO: compile steps here when we separate step compilation and execution...

	// The WaitForReady option below IS necessary but causes grpc to retry the rpc (basically) indefinitely. We need to
	// limit the Run request attempts.
	ctx, cancel := context.WithTimeout(ctx, waitForReadyTimeout)
	defer cancel()

	rrProto, err := toProto(runRequest)
	if err != nil {
		return err
	}

	if _, err := c.client.Run(ctx, rrProto, grpc.WaitForReady(true)); err != nil {
		return fmt.Errorf("run request failed for job %q: %w", runRequest.Id, err)
	}
	return nil
}

// Cancel sends a cancellation signal to the specific job to allow it to exit gracefully. Individual Function-types are
// responsible for implementing graceful exit.
func (c *StepRunnerClient) Cancel(ctx context.Context, jobID string) error {
	if _, err := c.client.Cancel(ctx, &proto.CancelRequest{Id: jobID}); err != nil {
		return fmt.Errorf("cancel job %q: %w", jobID, err)
	}
	return nil
}

// Close cancels the specified job-id (if running) and frees all resources associated with the job.
// Close blocks until the step exits, then frees all associated resources. Safe to call without a prior call to Cancel.
func (c *StepRunnerClient) Close(ctx context.Context, jobID string) error {
	if _, err := c.client.Close(ctx, &proto.CloseRequest{Id: jobID}); err != nil {
		return fmt.Errorf("closing job %q: %w", jobID, err)
	}
	return nil
}

// Status returns the Status of the specified job.
func (c *StepRunnerClient) Status(ctx context.Context, jobID string) (client.Status, error) {
	job, err := c.client.Status(ctx, &proto.StatusRequest{Id: jobID})
	if err != nil {
		return client.Status{}, fmt.Errorf("getting status for job %q: %w", jobID, err)
	}
	return fromProto(job.Jobs)[0], nil
}

// ListJobs returns the Status for all jobs running on the connected step-runner service.
func (c *StepRunnerClient) ListJobs(ctx context.Context) ([]client.Status, error) {
	jobs, err := c.client.Status(ctx, &proto.StatusRequest{})
	if err != nil {
		return nil, fmt.Errorf("listing jobs: %w", err)
	}
	return fromProto(jobs.Jobs), nil
}

// FollowLogs streams logs emitted by the specified job to the specified io.Writer.
func (c *StepRunnerClient) FollowLogs(ctx context.Context, jobID string, offset int64, writer io.Writer) (int64, error) {
	if writer == nil {
		return -1, errors.New("nil io.Writer")
	}

	ioStream, err := c.client.FollowLogs(ctx, &proto.FollowLogsRequest{Id: jobID, Offset: offset})
	if err != nil {
		return -1, fmt.Errorf("following logs for job %q: %w", jobID, err)
	}

	written := offset
	for {
		if ctx.Err() != nil {
			return -1, ctx.Err()
		}
		res, err := ioStream.Recv()
		if err != nil {
			if errors.Is(err, io.EOF) {
				log.Println("logs stream done")
				return written, nil
			}
			return written, fmt.Errorf("following logs: %w", err)
		}

		n, err := writer.Write(res.Data)
		written += int64(n)
		if err != nil {
			return written, fmt.Errorf("writing to log sink: %w", err)
		}
	}
}
