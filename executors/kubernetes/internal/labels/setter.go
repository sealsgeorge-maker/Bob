package labels

import (
	"fmt"
	"regexp"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/buildlogger"
)

var (
	runnerLabelNamespacePattern = regexp.MustCompile(`(?i)(^|.*\.)` + regexp.QuoteMeta(runnerLabelNamespace) + `(\/.*|$)`)
)

type SafeSetter struct {
	labels map[string]string
	logger buildlogger.Logger
	build  *common.Build
}

func NewSafeSetter(labels map[string]string, logger buildlogger.Logger, build *common.Build) *SafeSetter {
	return &SafeSetter{
		labels: labels,
		logger: logger,
		build:  build,
	}
}

func (s *SafeSetter) Set(key string, value string) {
	if len(key) < 1 {
		s.logger.Debugln("not setting pod label, key cannot be empty")
		return
	}

	if runnerLabelNamespacePattern.MatchString(key) {
		s.logger.Debugln(fmt.Sprintf("not setting pod label %q, overwrite of labels in the %q namespace is not allowed", key, runnerLabelNamespace))
		return
	}

	s.labels[key] = SanitizeLabel(s.build.Variables.ExpandValue(value))
}
