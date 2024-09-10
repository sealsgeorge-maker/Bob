package common

import "os"

type TestTraceProvider struct {
}

func (t TestTraceProvider) New(_ JobManager, _ RunnerConfig, _ *JobCredentials, _ int64) (JobTrace, error) {
	return &Trace{Writer: os.Stdout}, nil
}
