package common

import (
	"context"
	"io"
	"os"
	"sync"
	"sync/atomic"
)

type Trace struct {
	Writer     io.Writer
	cancelFunc context.CancelFunc
	abortFunc  context.CancelFunc
	mutex      sync.Mutex
	// the condition is inverted compared to the non-test trace implementation
	// this allows for the default value to be false while not having to use
	// a constructor
	disabled atomic.Bool

	finished chan struct{}
}

const ExitCodeUnsupportedOptions = 3

type JobFailureData struct {
	Reason   JobFailureReason
	ExitCode int
}

func (s *Trace) SetWriter(w io.Writer) {
	s.mutex.Lock()
	s.Writer = w
	s.mutex.Unlock()
}

func (s *Trace) Write(p []byte) (n int, err error) {
	if s.disabled.Load() {
		return len(p), nil
	}

	s.mutex.Lock()
	defer s.mutex.Unlock()

	if s.Writer == nil {
		return 0, os.ErrInvalid
	}
	return s.Writer.Write(p)
}

func (s *Trace) SetDebugModeEnabled(_ bool) {
}

func (s *Trace) Success() error {
	select {
	case s.finished <- struct{}{}:
	default:
	}

	return nil
}

func (s *Trace) Fail(err error, failureData JobFailureData) error {
	select {
	case s.finished <- struct{}{}:
	default:
	}

	return nil
}

func (s *Trace) SetCancelFunc(cancelFunc context.CancelFunc) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.cancelFunc = cancelFunc
}

func (s *Trace) Cancel() bool {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	if s.cancelFunc == nil {
		return false
	}

	s.cancelFunc()
	return true
}

func (s *Trace) SetAbortFunc(abortFunc context.CancelFunc) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.abortFunc = abortFunc
}

func (s *Trace) Abort() bool {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	if s.abortFunc == nil {
		return false
	}

	// Abort always have much higher importance than Cancel
	// as abort interrupts the execution
	s.cancelFunc = nil
	s.abortFunc()
	return true
}

func (s *Trace) SetFailuresCollector(fc FailuresCollector) {}

func (s *Trace) SetSupportedFailureReasonMapper(f SupportedFailureReasonMapper) {}

func (s *Trace) IsStdout() bool {
	return true
}

func (s *Trace) Start() {

}

func (s *Trace) Enable() {
	s.disabled.Store(false)
}

func (s *Trace) Disable() {
	s.disabled.Store(true)
}

func (s *Trace) Done() <-chan struct{} {
	s.mutex.Lock()
	if s.finished == nil {
		s.finished = make(chan struct{})
	}
	s.mutex.Unlock()

	return s.finished
}
