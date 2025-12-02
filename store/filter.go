package store

import (
	"time"

	"github.com/sirupsen/logrus"
	"gitlab.com/gitlab-org/gitlab-runner/common"
)

type jobFilter func(*common.Job) bool

func newCanResumeJobFilter(cfg *common.StoreConfig, logger logrus.FieldLogger) jobFilter {
	return func(job *common.Job) bool {
		buildState := job.State.GetBuildState()
		healthCheckAt := job.State.GetHealthCheckAt()
		timeSinceHealth := time.Since(healthCheckAt)
		retries := job.State.GetRetries()

		// Evaluate individual conditions
		isRunningOrPending := buildState == common.BuildRunRuntimeRunning || buildState == common.BuildRunStatePending
		isHealthCheckExpired := timeSinceHealth > cfg.GetHealthTimeout()
		isUnderRetryLimit := retries < cfg.GetMaxRetries()

		canResume := isRunningOrPending && isHealthCheckExpired && isUnderRetryLimit

		logger.WithFields(logrus.Fields{
			"job_id":                  job.ID,
			"job_state":               job.State.String(),
			"build_state":             buildState,
			"health_check_at":         healthCheckAt.Format("15:04:05"),
			"time_since_health_check": timeSinceHealth.String(),
			"health_timeout":          cfg.GetHealthTimeout().String(),
			"retries":                 retries,
			"max_retries":             cfg.GetMaxRetries(),
			"is_running_or_pending":   isRunningOrPending,
			"is_health_check_expired": isHealthCheckExpired,
			"is_under_retry_limit":    isUnderRetryLimit,
			"can_resume":              canResume,
			"filter":                  "canResume",
		}).Debug("Evaluating fault tolerance job resume eligibility")

		return canResume
	}
}

func newCanDeleteJobFilter(cfg *common.StoreConfig, logger logrus.FieldLogger) jobFilter {
	return func(job *common.Job) bool {
		buildState := job.State.GetBuildState()
		healthCheckAt := job.State.GetHealthCheckAt()
		timeSinceHealth := time.Since(healthCheckAt)
		retries := job.State.GetRetries()

		isFailedState := buildState == common.BuildRunRuntimeCanceled ||
			buildState == common.BuildRunRuntimeFailed ||
			buildState == common.BuildRunRuntimeTerminated ||
			buildState == common.BuildRunRuntimeTimedout
		isStale := timeSinceHealth > cfg.GetStaleTimeout()
		isOverRetryLimit := timeSinceHealth > cfg.GetHealthTimeout() &&
			retries >= cfg.GetMaxRetries()

		canDelete := isFailedState || isStale || isOverRetryLimit

		logger.WithFields(logrus.Fields{
			"job_id":                  job.ID,
			"job_state":               job.State.String(),
			"build_state":             buildState,
			"health_check_at":         healthCheckAt.Format("15:04:05"),
			"time_since_health_check": timeSinceHealth.String(),
			"health_timeout":          cfg.GetHealthTimeout().String(),
			"stale_timeout":           cfg.GetStaleTimeout().String(),
			"retries":                 retries,
			"max_retries":             cfg.GetMaxRetries(),
			"is_failed_state":         isFailedState,
			"is_stale":                isStale,
			"is_over_retry_limit":     isOverRetryLimit,
			"can_delete":              canDelete,
			"filter":                  "canDelete",
		}).Debug("Evaluating fault tolerance job deletion eligibility")

		return canDelete
	}
}
