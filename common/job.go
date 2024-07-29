package common

type Job struct {
	*JobResponse
	*JobRuntimeState
}

func NewJob(response *JobResponse) *Job {
	return &Job{
		JobResponse:     response,
		JobRuntimeState: NewJobRuntimeState(),
	}
}
