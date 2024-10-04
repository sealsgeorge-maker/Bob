package events

import (
	"context"
	"errors"
	"fmt"
	"time"

	pb "gitlab.com/gitlab-org/gitlab-runner/helpers/events/proto"
)

//go:generate protoc -I ./proto ./proto/jobs.proto --go_out=./

const (
	JobFinishedTopic = "gitlab-runner/jobs/finished"
	JobStartedTopic  = "gitlab-runner/jobs/started"
)

var (
	errUnknownJobRefType = errors.New("unknown job ref type")
	errUnknownJobState   = errors.New("unknown job state")
)

type RefType string

const (
	RefTypeBranch RefType = "branch"
	RefTypeTag    RefType = "tag"
)

type JobState string

const (
	JobStateUnknown    JobState = "unknown"
	JobStateRunning    JobState = "running"
	JobStateSucceeded  JobState = "succeeded"
	JobStateFailed     JobState = "failed"
	JobStateCancelled  JobState = "cancelled"
	JobStateTerminated JobState = "terminated"
	JobStateTimedOut   JobState = "timed_out"
)

type JobInfo struct {
	ID        int64
	Name      string
	ProjectID int64
	RepoURL   string
	Ref       string
	RefType   RefType
	SHA       string
	State     JobState
}

func newPBJobInfo(job JobInfo) (*pb.JobInfo, error) {
	refType, ok := pb.JobRepoRefType_value[string(job.RefType)]
	if !ok {
		return nil, fmt.Errorf("%w: %s", errUnknownJobRefType, job.RefType)
	}

	jobState, ok := pb.JobState_value[string(job.State)]
	if !ok {
		return nil, fmt.Errorf("%w: %s", errUnknownJobState, job.State)
	}

	ji := &pb.JobInfo{
		ID:        job.ID,
		Name:      job.Name,
		ProjectID: job.ProjectID,
		RepoURL:   job.RepoURL,
		Ref:       job.Ref,
		RefType:   pb.JobRepoRefType(refType),
		SHA:       job.SHA,
		State:     pb.JobState(jobState),
	}

	return ji, nil
}

func (p *Publisher) JobStarted(ctx context.Context, runner RunnerInfo, job JobInfo) error {
	ri := newPBRunnerInfo(runner)
	ji, err := newPBJobInfo(job)
	if err != nil {
		return err
	}

	msg := &pb.JobStartedMsg{
		RunnerInfo: ri,
		JobInfo:    ji,
	}

	return p.publish(ctx, JobStartedTopic, msg)
}

func (p *Publisher) JobFinished(ctx context.Context, runner RunnerInfo, job JobInfo, duration time.Duration) error {
	ri := newPBRunnerInfo(runner)
	ji, err := newPBJobInfo(job)
	if err != nil {
		return err
	}

	msg := &pb.JobFinishedMsg{
		RunnerInfo:      ri,
		JobInfo:         ji,
		DurationSeconds: duration.Seconds(),
	}

	return p.publish(ctx, JobFinishedTopic, msg)
}
