package runner

import "fmt"

// StepRunnerError marks an infrastructure fault: a bug in the step runner
// that the caller could not have prevented.
type StepRunnerError struct {
	err error
}

// NewStepRunnerError creates a StepRunnerError from a format string.
func NewStepRunnerError(format string, args ...any) error {
	return &StepRunnerError{err: fmt.Errorf(format, args...)}
}

func (e *StepRunnerError) Error() string { return e.err.Error() }

func (e *StepRunnerError) Unwrap() error { return e.err }
