package commands

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"gitlab.com/gitlab-org/labkit/fields"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
)

// Boot-verify canary: dispatches one synthetic job per [[runners]]
// section through the standard Build pipeline (Acquire → Prepare →
// Run → Cleanup), gating the Kubernetes /health/ready endpoint until
// every canary succeeds. Executor-agnostic by construction.

const (
	bootVerifyOverallTimeout = 5 * time.Minute
	bootVerifyScript         = "echo boot verify"
)

func (mr *RunCommand) runBootVerify() error {
	var runners []*common.RunnerConfig
	for _, r := range mr.configfile.Config().Runners {
		if r.BootVerify {
			runners = append(runners, r)
		}
	}

	logger := mr.log().WithField("phase", "boot-verify")
	if len(runners) == 0 {
		logger.Debug("No runners with boot_verify=true; skipping canary")
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), bootVerifyOverallTimeout)
	defer cancel()

	// Cancel ctx on stop signal so the canary aborts cleanly instead
	// of running its full timeout while the process is being torn down.
	abortCh := make(chan os.Signal, 1)
	signal.Notify(abortCh, syscall.SIGQUIT, syscall.SIGTERM, os.Interrupt)
	defer signal.Stop(abortCh)
	go func() {
		select {
		case <-abortCh:
			cancel()
		case <-ctx.Done():
		}
	}()

	logger.WithField("runners", len(runners)).Info("Running boot-verify canary")
	start := time.Now()

	// Run canaries in parallel; wait for all so operators see every
	// failure rather than just the first.
	var wg sync.WaitGroup
	errs := make([]error, len(runners))
	for i, runner := range runners {
		wg.Go(func() {
			if err := mr.bootVerifyOneRunner(ctx, runner); err != nil {
				errs[i] = fmt.Errorf("runner %q boot-verify failed: %w", runner.Name, err)
			}
		})
	}
	wg.Wait()

	if err := errors.Join(errs...); err != nil {
		return err
	}
	logger.WithField(fields.DurationS, time.Since(start).Seconds()).Info("Boot-verify canary complete")
	return nil
}

func (mr *RunCommand) bootVerifyOneRunner(ctx context.Context, runner *common.RunnerConfig) error {
	provider := mr.executorProviders.GetByName(runner.Executor)
	if provider == nil {
		return fmt.Errorf("no executor provider for %q", runner.Executor)
	}

	// Acquire returns "no free machines" until the idle pool warms.
	// Retry with backoff until ctx expires.
	executorData, err := acquireWithRetry(ctx, provider, runner)
	if err != nil {
		return fmt.Errorf("Acquire: %w", err)
	}
	defer provider.Release(runner, executorData)

	abortCh := make(chan os.Signal, 1)
	go func() {
		<-ctx.Done()
		abortCh <- os.Interrupt
	}()
	build, err := common.NewBuild(bootVerifyJobSpec(), runner, abortCh, executorData, provider)
	if err != nil {
		return fmt.Errorf("NewBuild: %w", err)
	}

	trace := newBootVerifyTrace(ctx)
	defer trace.Finish()

	if err := build.Run(mr.configfile.Config(), trace); err != nil {
		return fmt.Errorf("build.Run: %w\n--- build output ---\n%s", err, trace.dump())
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return nil
}

func acquireWithRetry(ctx context.Context, provider common.ExecutorProvider, runner *common.RunnerConfig) (common.ExecutorData, error) {
	backoff := time.Second
	var lastErr error
	for {
		data, err := provider.Acquire(runner)
		if err == nil {
			return data, nil
		}
		lastErr = err
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("ctx expired: %w", errors.Join(ctx.Err(), lastErr))
		case <-time.After(backoff):
		}
		if backoff < 10*time.Second {
			backoff += time.Second
		}
	}
}

func bootVerifyJobSpec() spec.Job {
	return spec.Job{
		// Negative ID makes the synthetic job trivially distinguishable
		// from real jobs in log scans.
		ID:    -time.Now().Unix(),
		Token: "boot-verify",
		JobInfo: spec.JobInfo{
			Name:  "boot-verify",
			Stage: "boot-verify",
		},
		Variables: spec.Variables{
			{Key: "GIT_STRATEGY", Value: "none", Public: true},
			{Key: "GIT_CHECKOUT", Value: "false", Public: true},
		},
		Steps: spec.Steps{
			{
				Name:    spec.StepNameScript,
				Script:  spec.StepScript{bootVerifyScript},
				Timeout: int((bootVerifyOverallTimeout - 30*time.Second).Seconds()),
				When:    spec.StepWhenOnSuccess,
			},
		},
	}
}

// noopTrace discards trace updates (no GitLab API counterpart for the
// synthetic job) and buffers build output; dumped only on canary failure.
type noopTrace struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	cancel context.CancelFunc
	abort  context.CancelFunc
}

func newBootVerifyTrace(parent context.Context) *noopTrace {
	_, cancel := context.WithCancel(parent)
	return &noopTrace{cancel: cancel}
}

func (t *noopTrace) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	return t.buf.Write(p)
}

// dump returns the buffered build output for failure diagnostics.
func (t *noopTrace) dump() string {
	t.mu.Lock()
	defer t.mu.Unlock()

	return t.buf.String()
}

func (t *noopTrace) Success() error {
	return nil
}

func (t *noopTrace) Fail(err error, _ common.JobFailureData) error {
	return nil
}

func (t *noopTrace) Finish() {
}

func (t *noopTrace) SetCancelFunc(cancelFunc context.CancelFunc) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.cancel = cancelFunc
}

func (t *noopTrace) Cancel() bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.cancel == nil {
		return false
	}

	t.cancel()
	return true
}

func (t *noopTrace) SetAbortFunc(abortFunc context.CancelFunc) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.abort = abortFunc
}

func (t *noopTrace) Abort() bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.abort == nil {
		return false
	}

	t.cancel = nil
	t.abort()
	return true
}

func (t *noopTrace) SetFailuresCollector(common.FailuresCollector) {}

func (t *noopTrace) SetSupportedFailureReasonMapper(common.SupportedFailureReasonMapper) {}

func (t *noopTrace) SetDebugModeEnabled(bool) {}

func (s *noopTrace) SetEnvironmentKey(_ string) {}

func (t *noopTrace) IsStdout() bool {
	return false
}
