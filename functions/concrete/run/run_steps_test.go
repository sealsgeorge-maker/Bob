//go:build !integration

package run

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// header builds a fixed-prefix header in the format the inner step-runner's
// timestamper emits. Tests fabricate the wire format directly rather than
// spinning up a real inner step-runner.
func header(streamType byte, partial bool) []byte {
	h := make([]byte, innerHeaderLen)
	// Static separators in the timestamp field.
	copy(h, "2026-05-05T12:00:00.000000Z ")
	h[28] = '0'
	h[29] = '0'
	h[innerStreamTypeOff] = streamType
	h[innerLineTypeOff] = innerLineFull
	if partial {
		h[innerLineTypeOff] = innerLinePartial
	}
	return h
}

func wireLine(streamType byte, partial bool, body string) []byte {
	out := header(streamType, partial)
	out = append(out, []byte(body)...)
	out = append(out, '\n')
	return out
}

func TestStreamSplitter_RoutesByStreamType(t *testing.T) {
	var stdout, stderr bytes.Buffer
	s := newStreamSplitter(&stdout, &stderr)

	wire := bytes.Join([][]byte{
		wireLine(innerStreamStdout, false, "out-1"),
		wireLine(innerStreamStderr, false, "err-1"),
		wireLine(innerStreamStdout, false, "out-2"),
	}, nil)

	_, err := s.Write(wire)
	require.NoError(t, err)
	require.NoError(t, s.Flush())

	assert.Equal(t, "out-1\nout-2\n", stdout.String())
	assert.Equal(t, "err-1\n", stderr.String())
}

func TestStreamSplitter_PartialMergesContinuation(t *testing.T) {
	var stdout, stderr bytes.Buffer
	s := newStreamSplitter(&stdout, &stderr)

	// Inner buffer-overflow: a single logical line was split across two
	// physical lines on the wire. The second carries the '+' marker so we
	// know the first's trailing '\n' was artificial.
	wire := bytes.Join([][]byte{
		wireLine(innerStreamStdout, false, "secre"),
		wireLine(innerStreamStdout, true, "t-token continues"),
	}, nil)

	_, err := s.Write(wire)
	require.NoError(t, err)
	require.NoError(t, s.Flush())

	assert.Equal(t, "secret-token continues\n", stdout.String())
	assert.Empty(t, stderr.String())
}

func TestStreamSplitter_PartialOnlyAffectsSameStream(t *testing.T) {
	var stdout, stderr bytes.Buffer
	s := newStreamSplitter(&stdout, &stderr)

	// stdout-Full then stderr-Full then stdout-Partial: the '+' on the
	// final line is a continuation of the FIRST stdout line, even though
	// an unrelated stderr line landed in between. The stderr line must
	// keep its '\n'.
	wire := bytes.Join([][]byte{
		wireLine(innerStreamStdout, false, "stdout-A"),
		wireLine(innerStreamStderr, false, "stderr-B"),
		wireLine(innerStreamStdout, true, "-continued"),
	}, nil)

	_, err := s.Write(wire)
	require.NoError(t, err)
	require.NoError(t, s.Flush())

	assert.Equal(t, "stdout-A-continued\n", stdout.String())
	assert.Equal(t, "stderr-B\n", stderr.String())
}

func TestStreamSplitter_HandlesPartialReads(t *testing.T) {
	var stdout, stderr bytes.Buffer
	s := newStreamSplitter(&stdout, &stderr)

	wire := wireLine(innerStreamStdout, false, "hello world")

	// Feed one byte at a time to make sure inBuf accumulation works.
	for _, b := range wire {
		_, err := s.Write([]byte{b})
		require.NoError(t, err)
	}
	require.NoError(t, s.Flush())

	assert.Equal(t, "hello world\n", stdout.String())
}

// TestStreamSplitter_BufferOverflowMergesForMasker checks the masking
// scenario: a phrase that straddles an inner buffer-overflow split must
// land contiguous in the splitter output, so the outer masker (which
// resets state on any non-matching byte, including injected '\n') can
// still match it.
func TestStreamSplitter_BufferOverflowMergesForMasker(t *testing.T) {
	wire := bytes.Join([][]byte{
		// First half ended on an artificial '\n' due to inner buffer
		// overflow; the trailing 'secre' carries the start of the
		// masked phrase.
		wireLine(innerStreamStdout, false, "lots of preamble... secre"),
		// Continuation: marker '+' tells us the previous '\n' wasn't
		// in the original logical line.
		wireLine(innerStreamStdout, true, "t-token continues"),
	}, nil)

	var stdout, stderr bytes.Buffer
	s := newStreamSplitter(&stdout, &stderr)
	_, err := s.Write(wire)
	require.NoError(t, err)
	require.NoError(t, s.Flush())

	// "secret-token" sits contiguous — what the outer masker needs.
	assert.Contains(t, stdout.String(), "secret-token continues")
	assert.NotContains(t, stdout.String(), "secre\n")
	assert.Empty(t, stderr.String())
}

func TestStreamSplitter_HeaderOnlyEmitsEmptyLine(t *testing.T) {
	var stdout, stderr bytes.Buffer
	s := newStreamSplitter(&stdout, &stderr)

	// A header followed by just '\n' is a legitimate empty line
	// (e.g. user code printed ""). The header bytes must be stripped
	// but the empty-line semantic preserved.
	line := append(header(innerStreamStdout, false), '\n')
	_, err := s.Write(line)
	require.NoError(t, err)
	require.NoError(t, s.Flush())

	assert.Equal(t, "\n", stdout.String())
	assert.Empty(t, stderr.String())
}

func TestStreamSplitter_TooShortDropped(t *testing.T) {
	var stdout, stderr bytes.Buffer
	s := newStreamSplitter(&stdout, &stderr)

	// Truly malformed: shorter than the header. Must not surface to
	// the trace.
	_, err := s.Write([]byte("garbage\n"))
	require.NoError(t, err)
	require.NoError(t, s.Flush())

	assert.Empty(t, stdout.String())
	assert.Empty(t, stderr.String())
}
