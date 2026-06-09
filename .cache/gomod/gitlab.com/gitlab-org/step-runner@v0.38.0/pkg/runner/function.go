package runner

import (
	ctx "context"

	"gitlab.com/gitlab-org/step-runner/proto"
)

type Function interface {
	Describer
	Run(ctx ctx.Context, stepsCtx *StepsContext) (*proto.StepResult, error)
}
