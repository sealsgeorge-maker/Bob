package script_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/dist/steps/script"
	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
)

func TestRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("script steps are not supported on Windows")
	}
	parentExportFile := filepath.Join(t.TempDir(), "parent_export_file")

	stdout := &bytes.Buffer{}
	globalCtx := bldr.GlobalContext(t).WithStdOutputs(stdout, stdout).Build()

	stepsCtx := bldr.StepsContext(t).
		WithInput("script", structpb.NewStringValue("echo 'Hello World'")).
		WithInput("parent_export_file", structpb.NewStringValue(parentExportFile)).
		WithEnv("PATH", os.Getenv("PATH")).
		WithGlobalContext(globalCtx).
		Build()

	err := script.Run(t.Context(), stepsCtx)
	require.NoError(t, err)
	require.Contains(t, stdout.String(), "Hello World")
}

// TestRun_Cancel exercises the cancellation paths introduced by wiring the
// builtin into JobCtrl.ListenCancel: a running script must exit when the job is
// cancelled via RequestCancel, or when the parent context is cancelled.
func TestRun_Cancel(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("script steps are not supported on Windows")
	}

	tests := map[string]struct {
		cancelFn func(jobCtrl *runner.JobCtrl, ctxCancel context.CancelFunc)
		ctxFn    func() (context.Context, context.CancelFunc)
	}{
		// Exercises the JobCtrl.ListenCancel path: RequestCancel closes the
		// JobCtrl channel, which cancels the derived cancelCtx that
		// gracefulexitcmd consumes, causing the running sleep to be terminated.
		"via job ctrl": {
			cancelFn: func(jobCtrl *runner.JobCtrl, _ context.CancelFunc) { jobCtrl.RequestCancel() },
			ctxFn:    func() (context.Context, context.CancelFunc) { return t.Context(), func() {} },
		},
		// Exercises the parent context cancellation path: cancelling the parent
		// ctx must also propagate to the derived cancelCtx used by the command.
		"via context": {
			cancelFn: func(_ *runner.JobCtrl, ctxCancel context.CancelFunc) { ctxCancel() },
			ctxFn:    func() (context.Context, context.CancelFunc) { return context.WithCancel(t.Context()) },
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctx, ctxCancel := test.ctxFn()

			// Non-zero graceful delay exercises the SIGTERM → WaitDelay → SIGKILL
			// path in gracefulexitcmd that the script builtin now uses.
			jobCtrl := runner.NewJobCtrl(100 * time.Millisecond)
			globalCtx := bldr.GlobalContext(t).WithJobCtrl(jobCtrl).Build()

			parentExportFile := filepath.Join(t.TempDir(), "parent_export_file")
			stepsCtx := bldr.StepsContext(t).
				WithInput("script", structpb.NewStringValue("sleep 30")).
				WithInput("parent_export_file", structpb.NewStringValue(parentExportFile)).
				WithEnv("PATH", os.Getenv("PATH")).
				WithGlobalContext(globalCtx).
				Build()

			done := make(chan struct{})
			var runErr error
			go func() {
				defer close(done)
				runErr = script.Run(ctx, stepsCtx)
			}()

			// Ensure the script exits before the test returns, even if an
			// assertion fails. This reaps the sleep subprocess and prevents
			// the goroutine from outliving the test.
			t.Cleanup(func() {
				jobCtrl.RequestCancel()
				ctxCancel()
				<-done
			})

			test.cancelFn(jobCtrl, ctxCancel)

			select {
			case <-done:
			case <-t.Context().Done():
				require.Fail(t, "script did not exit after cancellation")
			}

			require.Error(t, runErr)
		})
	}
}
