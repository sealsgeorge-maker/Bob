package run

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"

	"go.yaml.in/yaml/v3"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"gitlab.com/gitlab-org/gitlab-runner/functions/concrete/run/internal/innerstream"
	"gitlab.com/gitlab-org/step-runner/pkg/api"
	"gitlab.com/gitlab-org/step-runner/pkg/api/client"
	"gitlab.com/gitlab-org/step-runner/pkg/api/client/extended"
	"gitlab.com/gitlab-org/step-runner/schema/v1"
)

// envSocketPath is the env var the hosting step-runner advertises its socket
// path under. Mirrors commands/steps.EnvSocketPath; duplicated here to avoid
// pulling that import chain into the builtin.
const envSocketPath = "STEP_RUNNER_SOCKET"

// stepsPreamble is required by step-runner's YAML parser: an empty front
// matter document followed by the actual step list.
const stepsPreamble = "{}\n---\n"

// runUserSteps dispatches the user's `run:` keyword as a nested job through
// the step-runner that is hosting this concrete step. Concrete dials back
// into the same socket as a separate tenant ID derived from the outer job
// ID, so a failure in the user's steps is captured as an error here and
// the outer concrete step's surrounding stages (cache/artifacts/cleanup)
// continue to run.
func (r *Runner) runUserSteps(ctx context.Context, steps []schema.Step) error {
	steps_yaml, err := buildStepsYAML(steps)
	if err != nil {
		return fmt.Errorf("marshalling user steps: %w", err)
	}

	tenantID := strconv.FormatInt(r.config.ID, 10) + "-run"

	req := &client.RunRequest{
		Id:       tenantID,
		WorkDir:  r.env.WorkingDir,
		BuildDir: r.env.WorkingDir,
		Env:      r.env.Env,
		Steps:    steps_yaml,
	}
	if r.config.ScriptTimeout > 0 {
		t := r.config.ScriptTimeout
		req.Timeout = &t
	}

	dialer := unixSocketDialer(socketPath())
	cli, err := extended.New(dialer)
	if err != nil {
		return fmt.Errorf("dialing step-runner: %w", err)
	}
	//nolint:errcheck
	defer cli.CloseConn()

	splitter := innerstream.New(r.env.Stdout, r.env.Stderr)
	out := &extended.FollowOutput{Logs: splitter}

	status, err := cli.RunAndFollow(ctx, req, out)
	// Flush any line whose continuation marker we never saw.
	if ferr := splitter.Flush(); ferr != nil && err == nil {
		err = ferr
	}
	if err != nil {
		return fmt.Errorf("dispatching user steps: %w", err)
	}

	switch status.State {
	case client.StateSuccess:
		return nil
	case client.StateCancelled:
		return fmt.Errorf("%w: %s", ErrJobCanceled, status.Message)
	default:
		msg := status.Message
		if msg == "" {
			msg = status.State.String()
		}
		return errors.New(msg)
	}
}

func buildStepsYAML(steps []schema.Step) (string, error) {
	wrapper := &schema.Step{Run: steps}
	out, err := yaml.Marshal(wrapper)
	if err != nil {
		return "", err
	}
	return stepsPreamble + string(out), nil
}

func socketPath() string {
	if p, ok := os.LookupEnv(envSocketPath); ok && p != "" {
		return p
	}
	return api.DefaultSocketPath()
}

type unixSocketDialer string

func (d unixSocketDialer) Dial() (*grpc.ClientConn, error) {
	addr := string(d)
	return grpc.NewClient(
		"unix:"+addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, "unix", addr)
		}),
	)
}
