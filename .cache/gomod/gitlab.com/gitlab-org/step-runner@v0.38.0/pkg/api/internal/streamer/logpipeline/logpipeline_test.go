package logpipeline

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// nopCloser turns a bytes.Buffer into an io.WriteCloser so it can be
// used as a LogPipeline Sink in tests.
type nopCloser struct {
	*bytes.Buffer
	closed bool
}

func (n *nopCloser) Close() error {
	n.closed = true
	return nil
}

// timestampLinePrefix matches the per-line header the timestamper
// prepends to writes:
// "<RFC3339Nano timestamp> <2-hex stream id><stream type><append flag>".
var timestampLinePrefix = regexp.MustCompile(`(?m)^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{6}Z \d{2}[OE][ +]`)

func TestStreamTags(t *testing.T) {
	sink := &nopCloser{Buffer: new(bytes.Buffer)}
	p := New(Config{Sink: sink})

	_, _ = fmt.Fprintln(p.Stdout(), "out line")
	_, _ = fmt.Fprintln(p.Stderr(), "err line")
	_, _ = fmt.Fprintln(p.Rlog(), "diag line")

	require.NoError(t, p.Close())
	assert.True(t, sink.closed, "LogPipeline.Close did not close the sink")

	got := sink.String()
	for _, want := range []string{"01O out line", "01E err line", "02E diag line"} {
		assert.Containsf(t, got, want, "missing tagged line %q", want)
	}
}

func TestPreknownPhraseMaskedAcrossStdoutAndStderr(t *testing.T) {
	sink := &nopCloser{Buffer: new(bytes.Buffer)}
	p := New(Config{Sink: sink, MaskedPhrases: []string{"hunter2"}})

	_, _ = fmt.Fprintln(p.Stdout(), "login=admin password=hunter2")
	_, _ = fmt.Fprintln(p.Stderr(), "auth failed for hunter2")

	require.NoError(t, p.Close())
	assert.NotContains(t, sink.String(), "hunter2", "pre-known phrase leaked")
}

func TestAddMaskDirectiveWorksAcrossStreams(t *testing.T) {
	sink := &nopCloser{Buffer: new(bytes.Buffer)}
	p := New(Config{Sink: sink})

	// Declare the secret on stdout, then emit it on stderr afterwards.
	_, _ = fmt.Fprintln(p.Stdout(), "::add-mask::topsecret")
	_, _ = fmt.Fprintln(p.Stderr(), "deploy failed: topsecret")

	require.NoError(t, p.Close())
	assert.NotContains(t, sink.String(), "topsecret", "secret declared on stdout leaked")
}

func TestRlogNotBehindSanitizer(t *testing.T) {
	// Writes to Rlog should pass through untouched by the ::add-mask::
	// detector. Step Runner's own diagnostic output does not legitimately
	// emit workflow commands. The directive itself should land in the
	// sink rather than being intercepted.
	sink := &nopCloser{Buffer: new(bytes.Buffer)}
	p := New(Config{Sink: sink})

	_, _ = fmt.Fprintln(p.Rlog(), "::add-mask::not-a-secret")

	require.NoError(t, p.Close())
	stripped := timestampLinePrefix.ReplaceAllString(sink.String(), "")
	assert.Equal(t, "::add-mask::not-a-secret\n", stripped, "rlog content was modified")
}

func TestConcurrentWritesDoNotInterleave(t *testing.T) {
	const (
		writers        = 3
		linesPerWriter = 50
	)

	sink := &nopCloser{Buffer: new(bytes.Buffer)}
	p := New(Config{Sink: sink})

	var wg sync.WaitGroup
	emit := func(label string, w io.Writer) {
		defer wg.Done()
		for i := 0; i < linesPerWriter; i++ {
			_, _ = fmt.Fprintf(w, "%s line %d %s\n", label, i, strings.Repeat("x", 60))
		}
	}

	wg.Add(writers)
	go emit("OUT", p.Stdout())
	go emit("ERR", p.Stderr())
	go emit("LOG", p.Rlog())
	wg.Wait()

	require.NoError(t, p.Close())

	// Every line in the sink must start with a timestamper header and
	// end with a newline; no header should appear partway through a
	// line. If two streams interleaved mid-line, we'd see a line
	// without a leading header or with one in the middle.
	for i, line := range strings.SplitAfter(sink.String(), "\n") {
		if line == "" {
			continue
		}
		assert.Truef(t, timestampLinePrefix.MatchString(line), "line %d missing timestamper header: %q", i, line)
		// Header should appear exactly once, at the start.
		matches := timestampLinePrefix.FindAllString(line, -1)
		assert.LessOrEqualf(t, len(matches), 1, "line %d has %d headers (interleaving suspected): %q", i, len(matches), line)
	}
}

// A `marker\r\x1b[0K` write with no trailing \n must keep \r\x1b[0K
// adjacent in one trace entry. The buggy timestamper splits at \r and
// strands \x1b[0K on an `<id>+\x1b[0K` continuation entry.
func TestSectionMarkerDirectWrite(t *testing.T) {
	sink := &nopCloser{Buffer: new(bytes.Buffer)}
	p := New(Config{Sink: sink})

	_, err := p.Stdout().Write([]byte("section_start:1700000000:archive_cache\r\x1b[0K"))
	require.NoError(t, err)
	_, err = p.Stdout().Write([]byte("section_end:1700000000:archive_cache\r\x1b[0K"))
	require.NoError(t, err)
	require.NoError(t, p.Close())

	trace := sink.String()

	assert.Regexp(t, `section_start:\d+:archive_cache\r\x1b\[0K`, trace)
	assert.Regexp(t, `section_end:\d+:archive_cache\r\x1b\[0K`, trace)

	// Strip the legitimate marker tails so we only catch a stranded
	// `<id>+\x1b[0K` continuation entry.
	cleaned := regexp.MustCompile(`section_(start|end):\d+:archive_cache\r\x1b\[0K\n`).ReplaceAllString(trace, "")
	assert.NotRegexp(t, `\d{2}[OE]\+\x1b\[0K`, cleaned)
}
