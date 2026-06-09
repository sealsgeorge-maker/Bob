package integration

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/testutil"
	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
	"gitlab.com/gitlab-org/step-runner/proto"
)

func TestCustomFunctionRunsAsStep(t *testing.T) {
	t.Run("registered function can run as a step", func(t *testing.T) {
		stepYml := `
spec:
---
run:
  - name: payment
    func: builtin://my_funcs/pay_calculator
    inputs:
      amount: ${{ str(84 / 2) }}.00
    env:
      CURRENCY: £
  - name: render
    func: ./steps/echo
    inputs:
      echo: ${{ steps.payment.outputs.summary }}
`
		spec := bldr.ProtoSpec().
			WithInputSpec(map[string]*proto.Spec_Content_Input{"amount": {Type: proto.ValueType_string}}).
			WithOutputSpec(map[string]*proto.Spec_Content_Output{"summary": {Type: proto.ValueType_string}}).
			Build()

		def := func(ctx context.Context, builtinCtx runner.BuiltinContext) error {
			currency := builtinCtx.GetEnv("CURRENCY")
			amount, err := builtinCtx.GetInput("amount", runner.KindString)
			if err != nil {
				return err
			}

			content := fmt.Sprintf(`{"name":"summary","value":"You get paid %s%s"}`, currency, amount.GetStringValue())
			return os.WriteFile(builtinCtx.GetOutputFile(), []byte(content), 0o644)
		}

		_, logs, err := testutil.StepRunner(t).
			RegisterStepFunc("my_funcs/pay_calculator", spec, def).Run(stepYml)
		require.NoError(t, err)
		require.Contains(t, logs, "Running step name=payment")
		require.Contains(t, logs, "Running step name=render")
		require.Contains(t, logs, "You get paid £42.00")
	})
}
