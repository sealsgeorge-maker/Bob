package state

import "gitlab.com/gitlab-org/gitlab-runner/common"

type ExecutorState interface {
	PrepareRestore() error
	RunRestore(cmd common.ExecutorCommand) (bool, error)
	GetStateMetadata() any
}
