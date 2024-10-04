//go:build !integration

package events

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	pb "gitlab.com/gitlab-org/gitlab-runner/helpers/events/proto"
)

func TestSender_JobFinished(t *testing.T) {
	const (
		testRunnerHostname = "runner-hostname"
		testRunnerSystemID = "runner-system-id"
	)

	tt := map[string]struct {
		jobInfo           JobInfo
		publishError      error
		assertPublishCall func(t *testing.T, jobInfo JobInfo, jobDuration time.Duration) func(topic string, data []byte)
		assertError       func(t *testing.T, err error)
	}{
		"unknown ref type": {
			jobInfo: JobInfo{
				RefType: RefType("unknown"),
			},
			assertError: func(t *testing.T, err error) {
				assert.ErrorIs(t, err, errUnknownJobRefType)
			},
		},
		"publish error": {
			jobInfo: JobInfo{
				RefType: RefTypeBranch,
			},
			publishError: assert.AnError,
			assertError: func(t *testing.T, err error) {
				assert.ErrorIs(t, err, assert.AnError)
			},
		},
		"successful": {
			jobInfo: JobInfo{
				ID:        1123,
				Name:      "test job",
				ProjectID: 9905,
				RepoURL:   "gitlab.example.com/test-group/test-project",
				Ref:       "main",
				RefType:   RefTypeBranch,
				SHA:       "abc123",
			},
			assertPublishCall: func(t *testing.T, jobInfo JobInfo, jobDuration time.Duration) func(topic string, data []byte) {
				return func(topic string, data []byte) {
					assert.Equal(t, JobFinishedTopic, topic)

					jf := &pb.JobFinishedMsg{}
					err := proto.Unmarshal(data, jf)
					require.NoError(t, err)

					assert.Equal(t, testRunnerHostname, jf.RunnerInfo.Hostname)
					assert.Equal(t, testRunnerSystemID, jf.RunnerInfo.SystemID)

					assert.Equal(t, jobInfo.ID, jf.JobInfo.GetID())
					assert.Equal(t, jobInfo.SHA, jf.JobInfo.GetSHA())
					assert.Equal(t, jobInfo.RefType, RefType(pb.JobRepoRefType_name[int32(jf.JobInfo.GetRefType())]))

					assert.Equal(t, jobDuration.Seconds(), jf.GetDurationSeconds())
				}
			},
		},
	}

	for tn, tc := range tt {
		t.Run(tn, func(t *testing.T) {
			jobDuration := 3 * time.Second

			client := newMockBrokerClient(t)
			call := client.EXPECT().Publish(JobFinishedTopic, mock.Anything).Return(tc.publishError)

			if tc.assertPublishCall != nil {
				call.Run(tc.assertPublishCall(t, tc.jobInfo, jobDuration))
			}

			call.Maybe()

			s := NewPublisher(client)

			ri := RunnerInfo{
				Hostname: testRunnerHostname,
				SystemID: testRunnerSystemID,
			}

			ctx, cancelFn := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancelFn()

			err := s.JobFinished(ctx, ri, tc.jobInfo, jobDuration)
			if tc.assertError == nil {
				assert.NoError(t, err)
				return
			}

			tc.assertError(t, err)
		})
	}
}
