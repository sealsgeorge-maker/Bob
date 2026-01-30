package steps

import (
	"context"
	"log"

	job_creationv1 "gitlab.com/gitlab-org/gitlab-runner/proto/platform/job_creation/v1"
)

// JobCreationService implements the JobCreationServer interface
type JobCreationService struct {
	job_creationv1.UnimplementedJobCreationServer
}

// CreateJobs implements the CreateJobs RPC method
func (s *JobCreationService) CreateJobs(ctx context.Context, req *job_creationv1.CreateJobsRequest) (*job_creationv1.CreateJobsResponse, error) {
	log.Printf("JobCreationService: CreateJobs called with name=%s", req.Name)

	// Return mock response
	return &job_creationv1.CreateJobsResponse{
		Jobs: []*job_creationv1.Job{
			{
				Id:     "mock-job-1",
				Status: "created",
				Name:   req.Name,
			},
		},
	}, nil
}

// GetJob implements the GetJob RPC method
func (s *JobCreationService) GetJob(ctx context.Context, req *job_creationv1.GetJobRequest) (*job_creationv1.GetJobResponse, error) {
	log.Printf("JobCreationService: GetJob called with id=%s", req.Id)

	// Return mock response
	return &job_creationv1.GetJobResponse{
		Job: &job_creationv1.Job{
			Id:     req.Id,
			Status: "running",
			Name:   "mock job",
		},
	}, nil
}

// NewJobCreationHandler creates a handler that uses the service adapter
func NewJobCreationHandler() (ServiceHandler, error) {
	service := &JobCreationService{}
	return NewServiceAdapter("job_creation", service)
}
