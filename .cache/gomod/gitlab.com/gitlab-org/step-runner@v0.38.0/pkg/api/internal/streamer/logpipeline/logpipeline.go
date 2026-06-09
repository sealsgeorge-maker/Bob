// Package logpipeline composes a job's log pipeline: a sanitizer for secret
// masking, three timestampers (stdout, stderr, and rlog), and a shared
// mutex so per-line records from the layers don't interleave between
// streams in the sink.
package logpipeline

import (
	"errors"
	"io"
	"sync"

	"gitlab.com/gitlab-org/step-runner/pkg/api/internal/streamer/sanitizer"
	"gitlab.com/gitlab-org/step-runner/pkg/api/internal/streamer/timestamper"
)

// Stream IDs match GitLab Runner's log multiplexing: 1 is the "work"
// stream (step output) and 2 distinguishes Step Runner's own rlog
// diagnostics so consumers can tell them apart from step output.
const (
	workStreamNumber uint8 = 1
	rlogStreamNumber uint8 = 2
)

// LogPipeline is a Job's log writer stack. Stdout, Stderr, and Rlog
// return io.Writers that timestamp and secret-mask writes before
// forwarding to the supplied sink. Close drains the layers and closes
// the sink.
type LogPipeline struct {
	sink      io.Closer
	sanitizer *sanitizer.Sanitizer
	stdoutTS  io.Closer
	stderrTS  io.Closer
	rlogTS    io.Closer

	stdout io.Writer
	stderr io.Writer
	rlog   io.Writer
}

// Config configures a LogPipeline.
type Config struct {
	// Sink receives the timestamped bytes. The LogPipeline owns it and
	// closes it from Close.
	Sink io.WriteCloser

	// MaskedPhrases are pre-known secrets scrubbed from step stdout/
	// stderr — typically values of CI variables marked masked=true.
	MaskedPhrases []string
}

func New(cfg Config) *LogPipeline {
	stdoutTS := timestamper.New(cfg.Sink, timestamper.StdoutType, workStreamNumber, true)
	stderrTS := timestamper.New(cfg.Sink, timestamper.StderrType, workStreamNumber, true)
	rlogTS := timestamper.New(cfg.Sink, timestamper.StderrType, rlogStreamNumber, true)

	// Stdout and stderr share one Sanitizer so ::add-mask:: directives
	// on either stream register a secret that's masked in both. Rlog
	// stays out: Step Runner's own diagnostics wouldn't legitimately
	// emit ::add-mask::.
	san := sanitizer.New(sanitizer.Config{Phrases: cfg.MaskedPhrases}, stdoutTS, stderrTS)

	streamMu := &sync.Mutex{}
	return &LogPipeline{
		sink:      cfg.Sink,
		sanitizer: san,
		stdoutTS:  stdoutTS,
		stderrTS:  stderrTS,
		rlogTS:    rlogTS,
		stdout:    &syncWriter{mu: streamMu, w: san.Get(0)},
		stderr:    &syncWriter{mu: streamMu, w: san.Get(1)},
		rlog:      &syncWriter{mu: streamMu, w: rlogTS},
	}
}

func (p *LogPipeline) Stdout() io.Writer { return p.stdout }
func (p *LogPipeline) Stderr() io.Writer { return p.stderr }
func (p *LogPipeline) Rlog() io.Writer   { return p.rlog }

// Close drains the layers (sanitizer through timestampers, timestampers
// to sink) and closes the sink.
func (p *LogPipeline) Close() error {
	return errors.Join(
		p.sanitizer.Close(),
		p.stdoutTS.Close(),
		p.stderrTS.Close(),
		p.rlogTS.Close(),
		p.sink.Close(),
	)
}

// syncWriter serializes top-level Writes across stdout, stderr, and
// rlog with a shared mutex. Each layer below emits multiple underlying
// writes per Write, and they all share one sink — without this the
// per-line records would interleave between streams.
type syncWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (s *syncWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}
