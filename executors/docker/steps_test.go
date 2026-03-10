//go:build !integration

package docker

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"math"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/buildlogger"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/docker"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/trace"
)

// stdcopyFrame builds a Docker stdcopy multiplexed frame: an 8-byte header
// (stream type, 3 padding bytes, payload size as big-endian uint32) followed
// by the payload. Stream type 1 = stdout, 2 = stderr.
// See https://pkg.go.dev/github.com/moby/moby/client#Client.ContainerLogs
func stdcopyFrame(stream byte, data string) []byte {
	hdr := make([]byte, 8)
	hdr[0] = stream
	binary.BigEndian.PutUint32(hdr[4:], uint32(len(data)))
	return append(hdr, []byte(data)...)
}

func TestConnect_ContinuesStreamingAfterReady(t *testing.T) {
	c := docker.NewMockClient(t)
	e := &commandExecutor{}
	e.dockerConn = &dockerConnection{Client: c}
	e.buildContainer = &container.InspectResponse{
		ContainerJSONBase: &container.ContainerJSONBase{ID: "container.id"},
	}

	buf, err := trace.New()
	require.NoError(t, err)
	defer buf.Close()

	e.BuildLogger = buildlogger.New(&common.Trace{Writer: buf}, logrus.WithFields(logrus.Fields{}), buildlogger.Options{})

	pr, pw := io.Pipe()

	c.On("ContainerInspect", mock.Anything, "container.id").Return(container.InspectResponse{}, nil).Once()
	c.On("ContainerAttach", mock.Anything, "container.id", mock.Anything).Return(types.HijackedResponse{
		Conn:   &net.UnixConn{},
		Reader: bufio.NewReader(pr),
	}, nil).Once()

	waitCh := make(chan container.WaitResponse, 1)
	c.On("ContainerWait", mock.Anything, "container.id", container.WaitConditionNextExit).
		Return((<-chan container.WaitResponse)(waitCh), (<-chan error)(nil))
	c.On("ContainerStart", mock.Anything, "container.id", mock.Anything).Return(nil).Once()

	go func() {
		_, _ = pw.Write(stdcopyFrame(2, "step-runner is listening on socket /tmp/step-runner.sock\n"))
	}()

	dial, err := e.Connect(t.Context())
	require.NoError(t, err)
	require.NotNil(t, dial)

	postReadyMsg := "error: step-runner crashed\n"
	_, err = pw.Write(stdcopyFrame(2, postReadyMsg))
	require.NoError(t, err)
	pw.Close()

	assert.EventuallyWithT(t, func(ct *assert.CollectT) {
		contents, err := buf.Bytes(0, math.MaxInt64)
		assert.NoError(ct, err)
		assert.Contains(ct, string(contents), postReadyMsg)
	}, time.Second, 10*time.Millisecond)
}

func TestReadyWriter(t *testing.T) {
	tests := []struct {
		name           string
		writes         []string
		expectReady    bool
		expectedSocket string
	}{
		{
			name:           "single write with marker",
			writes:         []string{"step-runner is listening on socket /tmp/ready.sock\n"},
			expectReady:    true,
			expectedSocket: "/tmp/ready.sock",
		},
		{
			name:           "split write",
			writes:         []string{"step-runner is listening on socket ", "/tmp/split.sock", "\n"},
			expectReady:    true,
			expectedSocket: "/tmp/split.sock",
		},
		{
			name:           "marker in middle",
			writes:         []string{"prefix\nstep-runner is listening on socket /tmp/mid.sock\nsuffix"},
			expectReady:    true,
			expectedSocket: "/tmp/mid.sock",
		},
		{
			name:           "byte by byte",
			writes:         strings.Split("step-runner is listening on socket /tmp/bytes.sock\n", ""),
			expectReady:    true,
			expectedSocket: "/tmp/bytes.sock",
		},
		{
			name:           "false start then match",
			writes:         []string{"step-runner is not ready\nstep-runner is listening on socket /tmp/false.sock\n"},
			expectReady:    true,
			expectedSocket: "/tmp/false.sock",
		},
		{
			name:           "multiple markers",
			writes:         []string{"step-runner is listening on socket /tmp/first.sock\nstep-runner is listening on socket /tmp/second.sock\n"},
			expectReady:    true,
			expectedSocket: "/tmp/first.sock",
		},
		{
			name:        "no match",
			writes:      []string{"no match here"},
			expectReady: false,
		},
		{
			name:        "partial match only",
			writes:      []string{"step-runner is ready. socket:"},
			expectReady: false,
		},
		{
			name:        "empty write",
			writes:      []string{""},
			expectReady: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			w, ready := newReadyWriter(t.Context(), &buf)

			for _, s := range tt.writes {
				_, err := w.Write([]byte(s))
				require.NoError(t, err)
			}

			select {
			case socket, ok := <-ready:
				if !tt.expectReady {
					t.Fatal("expected channel to be open")
				}
				require.True(t, ok, "expected channel to be closed after write")
				assert.Equal(t, tt.expectedSocket, socket)
			default:
				if tt.expectReady {
					t.Fatal("expected channel to be closed")
				}
			}
			if tt.expectReady {
				_, ok := <-ready
				require.False(t, ok, "expected channel to be closed after first read")
			}

			expected := strings.Join(tt.writes, "")
			assert.Equal(t, expected, buf.String(), "all data should be proxied")
		})
	}
}

func TestReadyWriter_ContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	var buf bytes.Buffer
	_, ready := newReadyWriter(ctx, &buf)

	cancel()

	select {
	case <-ready:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("expected channel to close on context cancellation")
	}
}
