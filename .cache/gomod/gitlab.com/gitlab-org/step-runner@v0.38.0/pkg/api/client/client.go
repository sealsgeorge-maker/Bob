package client

import (
	"time"
)

// State is an enumerations of the states a step can be in during execution.
type State int32

const (
	StateUnspecified State = 0
	StateRunning     State = 1
	StateSuccess     State = 2
	StateFailure     State = 3
	StateCancelled   State = 4
)

var statusString = map[State]string{
	StateUnspecified: "unspecified",
	StateRunning:     "running",
	StateSuccess:     "success",
	StateFailure:     "failure",
	StateCancelled:   "cancelled",
}

func (s State) String() string { return statusString[s] }
func Ptr[T any](v T) *T        { return &v }

// ErrorKind classifies the error reported in a job status.
type ErrorKind int32

// These values must match proto.StatusError_ErrorKind.
const (
	ErrorUnknown     ErrorKind = 0
	ErrorStepFailure ErrorKind = 1
	ErrorInternal    ErrorKind = 2
	ErrorCancelled   ErrorKind = 3
	ErrorTimeout     ErrorKind = 4
)

var errorKindString = map[ErrorKind]string{
	ErrorUnknown:     "unknown",
	ErrorStepFailure: "step_failure",
	ErrorInternal:    "internal",
	ErrorCancelled:   "cancelled",
	ErrorTimeout:     "timeout",
}

func (k ErrorKind) String() string { return errorKindString[k] }

type (
	// Status captures the overall status of a RunRequest execution
	Status struct {
		Id        string
		Message   string
		State     State
		StartTime time.Time
		EndTime   time.Time
		ErrorKind ErrorKind
	}

	Variable struct {
		Key    string
		Value  string
		File   bool
		Masked bool
	}

	// RunRequest captures the parameters for a step execution request.
	RunRequest struct {
		Id      string
		WorkDir string
		Env     map[string]string
		Steps   string

		Variables []Variable
		BuildDir  string

		Timeout             *time.Duration
		GracefulExitTimeout *time.Duration
	}
)
