//go:build !integration

package buildlogger

import (
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// preStampedLine is a line in the runner timestamper's wire format: a
// 28-byte timestamp ending with 'Z ' followed by the body. Tests rely on
// byte 26 being 'Z' for stepRunnerStream to pick the passthrough writer.
const preStampedLine = "2026-05-05T12:00:00.000000Z hello-from-step-runner\n"

func newStepRunnerLogger(t *testing.T, jt Trace, maskPhrases ...string) Logger {
	t.Helper()
	return New(jt, logrus.WithField("test", t.Name()), Options{
		Timestamping: true,
		MaskPhrases:  maskPhrases,
	})
}

func TestStepRunnerStream_PreStampedPassesThrough(t *testing.T) {
	jt := newFakeJobTrace()
	l := newStepRunnerLogger(t, jt)

	w := l.StepRunnerStream(StreamWorkLevel, Stdout)
	_, err := w.Write([]byte(preStampedLine))
	require.NoError(t, err)
	require.NoError(t, w.Close())

	// Byte-for-byte: no second timestamp prepended, no extra wrapping.
	assert.Equal(t, preStampedLine, jt.Read())
}

func TestStepRunnerStream_PlainDataGoesWrapped(t *testing.T) {
	jt := newFakeJobTrace()
	l := newStepRunnerLogger(t, jt)

	w := l.StepRunnerStream(StreamWorkLevel, Stdout)
	_, err := w.Write([]byte("plain output\n"))
	require.NoError(t, err)
	require.NoError(t, w.Close())

	// Wrapped path stamps the line with its own timestamp; the trailing
	// content is preserved.
	out := jt.Read()
	assert.NotEqual(t, "plain output\n", out)
	assert.Contains(t, out, "plain output")
	assert.Contains(t, out, "Z ") // runner timestamp suffix
}

func TestStepRunnerStream_PreStampedSkipsMasker(t *testing.T) {
	jt := newFakeJobTrace()
	// The masker would normally redact "secret-token". Passthrough means
	// it doesn't run at all on pre-stamped data — the inner step-runner
	// is expected to have applied masking already.
	l := newStepRunnerLogger(t, jt, "secret-token")

	w := l.StepRunnerStream(StreamWorkLevel, Stdout)
	line := "2026-05-05T12:00:00.000000Z contains secret-token literally\n"
	_, err := w.Write([]byte(line))
	require.NoError(t, err)
	require.NoError(t, w.Close())

	assert.Equal(t, line, jt.Read())
}

func TestStepRunnerStream_PlainDataIsMasked(t *testing.T) {
	jt := newFakeJobTrace()
	l := newStepRunnerLogger(t, jt, "secret-token")

	w := l.StepRunnerStream(StreamWorkLevel, Stdout)
	_, err := w.Write([]byte("contains secret-token literally\n"))
	require.NoError(t, err)
	require.NoError(t, w.Close())

	out := jt.Read()
	assert.Contains(t, out, "[MASKED]")
	assert.NotContains(t, out, "secret-token")
}

func TestStepRunnerStream_ShortFirstWriteGoesWrapped(t *testing.T) {
	jt := newFakeJobTrace()
	l := newStepRunnerLogger(t, jt)

	w := l.StepRunnerStream(StreamWorkLevel, Stdout)
	// Shorter than 27 bytes — the byte-26 check must not panic and must
	// fall back to the wrapped writer.
	_, err := w.Write([]byte("short\n"))
	require.NoError(t, err)
	require.NoError(t, w.Close())

	out := jt.Read()
	assert.Contains(t, out, "short")
	assert.Contains(t, out, "Z ") // got stamped
}

func TestStepRunnerStream_ChoicePersists(t *testing.T) {
	jt := newFakeJobTrace()
	l := newStepRunnerLogger(t, jt)

	w := l.StepRunnerStream(StreamWorkLevel, Stdout)
	// First write is pre-stamped, locking in the passthrough writer.
	_, err := w.Write([]byte(preStampedLine))
	require.NoError(t, err)
	// A subsequent write that happens NOT to start with a timestamp must
	// still go through passthrough — the choice is made once.
	_, err = w.Write([]byte("trailing-without-stamp\n"))
	require.NoError(t, err)
	require.NoError(t, w.Close())

	out := jt.Read()
	assert.Contains(t, out, preStampedLine)
	assert.Contains(t, out, "trailing-without-stamp\n")
	// And no second wrapping — only one 'Z ' suffix (the one in
	// preStampedLine), not a fresh timestamp on the trailing write.
	assert.Equal(t, 1, strings.Count(out, "Z "))
}

func TestStepRunnerStream_CloseWithoutWrite(t *testing.T) {
	jt := newFakeJobTrace()
	l := newStepRunnerLogger(t, jt)

	w := l.StepRunnerStream(StreamWorkLevel, Stdout)
	// Close before any write should not panic and should pick a writer.
	require.NoError(t, w.Close())
	assert.Empty(t, jt.Read())
}
