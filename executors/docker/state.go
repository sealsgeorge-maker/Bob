package docker

import (
	"bytes"
	"context"
	"encoding/gob"
	"errors"
	"io"
	"sync/atomic"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/pkg/stdcopy"
	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/buildlogger"
)

func init() {
	gob.Register(&executorState{})
}

type executorState struct {
	helperContainer *types.ContainerJSON
	buildContainer  *types.ContainerJSON
	offset          int64
}

type encodedExecutorState struct {
	HelperContainer string
	BuildContainer  string
	Offset          int64
}

func (e *executorState) GobEncode() ([]byte, error) {
	obj := encodedExecutorState{}
	if e.helperContainer != nil {
		obj.HelperContainer = e.helperContainer.ID
	}
	if e.buildContainer != nil {
		obj.BuildContainer = e.buildContainer.ID
	}

	obj.Offset = e.offset

	var buf bytes.Buffer
	err := gob.NewEncoder(&buf).Encode(&obj)
	return buf.Bytes(), err
}

func (e *executorState) GobDecode(data []byte) error {
	obj := encodedExecutorState{}
	err := gob.NewDecoder(bytes.NewReader(data)).Decode(&obj)
	if err != nil {
		return err
	}

	e.helperContainer = &types.ContainerJSON{
		ContainerJSONBase: &types.ContainerJSONBase{
			ID: obj.HelperContainer,
		},
	}

	e.buildContainer = &types.ContainerJSON{
		ContainerJSONBase: &types.ContainerJSONBase{
			ID: obj.BuildContainer,
		},
	}

	e.offset = obj.Offset

	return nil

}

func (s *commandExecutor) GetState() any {
	return s.state
}

func (s *commandExecutor) SetState(a any) bool {
	state, ok := a.(*executorState)
	if ok {
		s.state = state
	}

	return ok
}

func (s *commandExecutor) Restore(ctx context.Context) error {
	helper, err := s.client.ContainerInspect(ctx, s.state.helperContainer.ID)
	if err != nil {
		return err
	}

	build, err := s.client.ContainerInspect(ctx, s.state.buildContainer.ID)
	if err != nil {
		return err
	}

	s.state.helperContainer = &helper
	s.state.buildContainer = &build

	return nil
}

func (s *commandExecutor) Resume(cmd common.ExecutorCommand) error {
	stream, err := s.client.ContainerLogs(cmd.Context, s.state.buildContainer.Name, types.ContainerLogsOptions{
		ShowStdout: true,
		ShowStderr: true,
		Follow:     true,
	})
	if err != nil {
		return err
	}
	defer stream.Close()

	outPipe, inPipe := io.Pipe()

	stdout := &stateWriteCloser{
		WriteCloser: s.BuildLogger.Stream(buildlogger.StreamWorkLevel, buildlogger.Stdout),
		state:       s.state,
	}
	defer stdout.Close()

	multiplexStreamDone := make(chan error, 1)
	go func() {
		// Just want to hack around the multiplexing of the docker stream
		_, stdoutErr := stdcopy.StdCopy(inPipe, inPipe, stream)
		multiplexStreamDone <- stdoutErr
	}()

	logStreamDone := make(chan error, 1)
	go func() {
		_, err = io.CopyN(io.Discard, outPipe, s.state.offset)
		if err != nil {
			logStreamDone <- err
			return
		}

		_, err = io.Copy(stdout, outPipe)
		if err != nil {
			logStreamDone <- err
		}
	}()

	select {
	case <-cmd.Context.Done():
		err = errors.New("aborted")
	case err = <-multiplexStreamDone:
	case err = <-logStreamDone:
	}

	if err != nil {
		return err
	}

	return s.waiter.StopKillWait(cmd.Context, s.state.buildContainer.ID, nil, nil)
}

type stateWriteCloser struct {
	io.WriteCloser

	state *executorState
}

func (s *stateWriteCloser) Write(p []byte) (n int, err error) {
	n, err = s.WriteCloser.Write(p)
	atomic.AddInt64(&s.state.offset, int64(n))
	return n, err
}
