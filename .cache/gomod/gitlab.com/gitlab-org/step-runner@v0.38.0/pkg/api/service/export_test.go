package service

import (
	"time"

	"gitlab.com/gitlab-org/step-runner/pkg/api/internal/jobs"
	"gitlab.com/gitlab-org/step-runner/proto"
)

func (s *StepRunnerService) GetJob(id string) (*jobs.Job, bool) { return s.jobs.Get(id) }

var (
	UnaryPanicRecovery  = unaryPanicRecovery
	StreamPanicRecovery = streamPanicRecovery
)

func (s *StepRunnerService) PutJob(id string, j *jobs.Job) { s.jobs.Put(id, j) }

func GetGracefulExitTimeout(job *proto.Job) (time.Duration, error) {
	return getGracefulExitTimeout(job)
}

func MaskedVariableValues(job *proto.Job) []string {
	return maskedVariableValues(job)
}
