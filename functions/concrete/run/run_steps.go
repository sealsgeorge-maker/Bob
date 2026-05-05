package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"

	"go.yaml.in/yaml/v3"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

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

	splitter := newStreamSplitter(r.env.Stdout, r.env.Stderr)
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

// streamSplitter parses the wire format step-runner's timestamper emits and
// re-routes its content to the outer step-runner's stdout/stderr writers.
// The outer step-runner re-stamps everything its builtins write, so without
// this every nested log line would carry two stacked timestamps.
//
// Header layout (see step-runner's internal/streamer/timestamper):
//
//	bytes 0..27  "YYYY-MM-DDTHH:MM:SS.uuuuuuZ "  (timestamp + space)
//	bytes 28..29 stream id (2 hex digits)
//	byte  30     stream type   ('O' = stdout, 'E' = stderr)
//	byte  31     line type     (' ' = full,   '+' = continuation)
//
// Every emitted physical line on the wire ends in '\n' — including
// '\r'-flushed partial lines, where the timestamper appends '\n' itself.
//
// A line type of '+' means "this is a continuation of the previous line on
// my stream"; the previous line's '\n' was an artificial split (buffer
// overflow or '\r' flush) and is not part of the original logical line.
// To keep the outer masker — which matches phrases byte-by-byte and resets
// on any mismatch — from being broken by these injected newlines, we hold
// the most recent line per stream and strip its trailing '\n' when the
// next line on the same stream signals it was a continuation.
const (
	innerHeaderLen     = 32
	innerStreamTypeOff = 30
	innerLineTypeOff   = 31

	innerStreamStdout = 'O'
	innerStreamStderr = 'E'
	innerLineFull     = ' '
	innerLinePartial  = '+'
)

type streamSplitter struct {
	stdout io.Writer
	stderr io.Writer

	inBuf []byte // bytes received but not yet terminated by '\n'

	pendingStdout []byte // body (incl. trailing '\n') of last stdout line
	pendingStderr []byte // body (incl. trailing '\n') of last stderr line
}

func newStreamSplitter(stdout, stderr io.Writer) *streamSplitter {
	return &streamSplitter{stdout: stdout, stderr: stderr}
}

func (s *streamSplitter) Write(p []byte) (int, error) {
	written := 0
	for len(p) > 0 {
		nl := bytes.IndexByte(p, '\n')
		if nl == -1 {
			s.inBuf = append(s.inBuf, p...)
			return written + len(p), nil
		}
		s.inBuf = append(s.inBuf, p[:nl+1]...)
		if err := s.consumeLine(); err != nil {
			return written, err
		}
		s.inBuf = s.inBuf[:0]
		written += nl + 1
		p = p[nl+1:]
	}
	return written, nil
}

// Flush drains any line whose continuation marker we never saw; safe to
// call multiple times. The runner package has no Close hook on
// extended.FollowOutput.Logs, so callers invoke this after RunAndFollow
// returns.
func (s *streamSplitter) Flush() error {
	if err := s.flushOne(&s.pendingStdout, s.stdout); err != nil {
		return err
	}
	return s.flushOne(&s.pendingStderr, s.stderr)
}

func (s *streamSplitter) flushOne(pending *[]byte, w io.Writer) error {
	if len(*pending) == 0 {
		return nil
	}
	_, err := w.Write(*pending)
	*pending = (*pending)[:0]
	return err
}

func (s *streamSplitter) consumeLine() error {
	line := s.inBuf
	if len(line) <= innerHeaderLen {
		// Malformed (shorter than the prefix). Drop it rather than emit
		// header bytes to the trace.
		return nil
	}

	streamType := line[innerStreamTypeOff]
	lineType := line[innerLineTypeOff]
	body := line[innerHeaderLen:]

	pending, w := &s.pendingStdout, s.stdout
	if streamType == innerStreamStderr {
		pending, w = &s.pendingStderr, s.stderr
	}

	if len(*pending) > 0 {
		out := *pending
		if lineType == innerLinePartial && out[len(out)-1] == '\n' {
			out = out[:len(out)-1]
		}
		if _, err := w.Write(out); err != nil {
			return err
		}
	}

	*pending = append((*pending)[:0], body...)
	return nil
}
