// Package cpuparser implements a CPU cycle parser Writer that extracts
// CPU cycle count information from GitLab Runner profiling logs and
// reports metrics to Prometheus.
package cpuparser

import (
	"io"
	"regexp"
	"strconv"

	"github.com/sirupsen/logrus"
)

// CPUMetricsReporter defines the interface for reporting CPU cycle metrics
type CPUMetricsReporter interface {
	ReportCPUCycles(cycles int64)
}

// CPUParser is a writer that scans log output for CPU profiling information
type CPUParser struct {
	next     io.WriteCloser
	reporter CPUMetricsReporter
	logger   logrus.FieldLogger
	regex    *regexp.Regexp
}

// New returns a new CPUParser that wraps the given writer
func New(w io.WriteCloser, reporter CPUMetricsReporter, logger logrus.FieldLogger) *CPUParser {
	// Pattern to match: [GitLab Runner CPU Profiler] Total CPU cycles consumed: <number>
	regex := regexp.MustCompile(`\[GitLab Runner CPU Profiler\] Total CPU cycles consumed: (\d+)`)

	return &CPUParser{
		next:     w,
		reporter: reporter,
		logger:   logger,
		regex:    regex,
	}
}

// Write scans the input for CPU cycle information and passes data through to the next writer
func (p *CPUParser) Write(data []byte) (int, error) {
	// Check for CPU cycle information in the log output
	if matches := p.regex.FindSubmatch(data); len(matches) > 1 {
		if cycles, err := strconv.ParseInt(string(matches[1]), 10, 64); err == nil {
			p.logger.WithField("cpu_cycles", cycles).Debug("Parsed CPU cycles from job output")
			if p.reporter != nil {
				p.reporter.ReportCPUCycles(cycles)
			}
		} else {
			p.logger.WithError(err).Warn("Failed to parse CPU cycles from job output")
		}
	}

	// Pass data through to the next writer
	return p.next.Write(data)
}

// Close closes the underlying writer
func (p *CPUParser) Close() error {
	return p.next.Close()
}
