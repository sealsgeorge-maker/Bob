package common

type Job struct {
	*JobResponse
	State *JobRuntimeState
}

func NewJob(response *JobResponse) *Job {
	return &Job{
		JobResponse: response,
		State:       NewJobRuntimeState(),
	}
}
