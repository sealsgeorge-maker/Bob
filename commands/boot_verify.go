package commands

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jpillora/backoff"
	"gitlab.com/gitlab-org/labkit/fields"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
)

// Boot-verify runs one synthetic job per [[runners]] section through the
// normal build pipeline and gates the Kubernetes /health/ready endpoint
// until every job succeeds. It works with any executor.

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

	// Cancel on a stop signal so we don't wait out the full timeout while the
	// process is shutting down.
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

	// Acquire returns "no free machines" until the idle pool warms, so retry.
	executorData, err := acquireWithRetry(ctx, provider, runner)
	if err != nil {
		return fmt.Errorf("Acquire: %w", err)
	}
	defer provider.Release(runner, executorData)

	build, err := common.NewBuild(bootVerifyJobSpec(), runner, make(chan os.Signal, 1), executorData, provider)
	if err != nil {
		return fmt.Errorf("NewBuild: %w", err)
	}

	trace := newBootVerifyTrace()
	defer trace.Finish()

	if err := build.Run(ctx, mr.configfile.Config(), trace); err != nil {
		return fmt.Errorf("build.Run: %w\n--- build output ---\n%s", err, trace.dump())
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return nil
}

func acquireWithRetry(ctx context.Context, provider common.ExecutorProvider, runner *common.RunnerConfig) (common.ExecutorData, error) {
	bo := &backoff.Backoff{Min: time.Second, Max: 10 * time.Second, Factor: 2, Jitter: true}
	timer := time.NewTimer(bo.Duration())
	defer timer.Stop()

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
		case <-timer.C:
		}
		timer.Reset(bo.Duration())
	}
}

const (
	// bootVerifyIDCounterBits is how many low bits of a synthetic job ID hold
	// the rolling counter. The canary runs one job per [[runners]] section, so
	// only a handful are ever in flight; the counter wraps within these bits,
	// which is harmless at that concurrency.
	bootVerifyIDCounterBits = 16
	bootVerifyIDCounterMask = int64(1)<<bootVerifyIDCounterBits - 1
	// bootVerifyIDBase sets every bit above the counter to 1 while leaving the
	// sign bit clear, carving synthetic IDs out of the high, positive end of the
	// int64 space. Real p_ci_builds.id is ~1.5e10 (~2^34) and grows slowly, so
	// this region won't collide for the foreseeable future, and the IDs stay
	// positive so no downstream consumer has to cope with a negative job ID.
	bootVerifyIDBase = math.MaxInt64 &^ bootVerifyIDCounterMask
)

// bootVerifyJobSeq feeds the rolling counter in nextBootVerifyJobID.
var bootVerifyJobSeq atomic.Int64

// nextBootVerifyJobID returns a unique synthetic job ID from the reserved high
// region of the int64 space (see bootVerifyIDBase). Concurrently launched
// canary jobs get distinct IDs; the counter wraps within bootVerifyIDCounterBits.
func nextBootVerifyJobID() int64 {
	return bootVerifyIDBase | (bootVerifyJobSeq.Add(1) & bootVerifyIDCounterMask)
}

// bootVerifyJobSpec builds the synthetic job. It sets no image, so the docker
// and kubernetes executors run it on their configured default image.
func bootVerifyJobSpec() spec.Job {
	return spec.Job{
		// Synthetic, unique ID drawn from a reserved high region of the int64
		// space (see nextBootVerifyJobID), so it never collides with a real,
		// growing job ID or with another concurrent canary.
		ID:    nextBootVerifyJobID(),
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

// noopTrace discards trace updates, since the synthetic job has no GitLab API
// counterpart. It buffers build output, which is dumped only when a job fails.
type noopTrace struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	cancel context.CancelFunc
	abort  context.CancelFunc
}

// newBootVerifyTrace returns a trace whose cancel/abort funcs start nil;
// build.Run installs the real ones via SetCancelFunc/SetAbortFunc. Boot-verify
// cancellation is driven by the context passed to build.Run, so the trace does
// not hold its own context.
func newBootVerifyTrace() *noopTrace {
	return &noopTrace{}
}

func (t *noopTrace) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	return t.buf.Write(p)
}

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
