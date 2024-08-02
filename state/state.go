package state

import (
	"context"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

type ExecutorState interface {
	Restore(ctx context.Context) error
	RunRestore(cmd common.ExecutorCommand) (bool, error)
	StateMetadata() any
	SetStateMetadata(any)
}
