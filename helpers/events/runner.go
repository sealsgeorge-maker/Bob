package events

import (
	pb "gitlab.com/gitlab-org/gitlab-runner/helpers/events/proto"
)

//go:generate protoc -I ./proto ./proto/runner.proto --go_out=./

type RunnerInfo struct {
	Hostname string
	SystemID string
}

func newPBRunnerInfo(ri RunnerInfo) *pb.RunnerInfo {
	return &pb.RunnerInfo{
		Hostname: ri.Hostname,
		SystemID: ri.SystemID,
	}
}
