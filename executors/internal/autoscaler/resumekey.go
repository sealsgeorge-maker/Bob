package autoscaler

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

var _ common.ResumeKey = (*AutoscalerResumeKey)(nil)

// AutoscalerResumeKey is the full resume key for the autoscaler provider.
type AutoscalerResumeKey struct {
	RunnerID       int64
	SystemID       string
	AcquisitionKey string
	ExecutorData   common.ExecutorResumeData
}

// String serializes the resume key into wire format.
func (k *AutoscalerResumeKey) String() string {
	fields := map[string]string{"acquisition-key": k.AcquisitionKey}
	if k.ExecutorData != nil {
		for key, val := range k.ExecutorData.Marshal() {
			fields[key] = val
		}
	}
	return composeResumeKey(k.RunnerID, k.SystemID, fields)
}

// ParseAutoscalerResumeKey parses a resume key string into typed components.
// Returns the autoscaler key and remaining executor-specific fields.
func ParseAutoscalerResumeKey(raw string) (*AutoscalerResumeKey, map[string]string, error) {
	runnerID, systemID, fields, err := parseResumeKeyFields(raw)
	if err != nil {
		return nil, nil, err
	}
	acqKey := fields["acquisition-key"]
	if acqKey == "" {
		return nil, nil, fmt.Errorf("resume key missing acquisition-key")
	}
	delete(fields, "acquisition-key")
	return &AutoscalerResumeKey{
		RunnerID:       runnerID,
		SystemID:       systemID,
		AcquisitionKey: acqKey,
	}, fields, nil
}

// composeResumeKey serializes fields into the resume key wire format.
// Format: <runner-id>/<system-id>/<key>="<value>",<key>="<value>",...
func composeResumeKey(runnerID int64, systemID string, fields map[string]string) string {
	pairs := make([]string, 0, len(fields))
	for k, v := range fields {
		pairs = append(pairs, fmt.Sprintf("%s=%q", k, v))
	}
	sort.Strings(pairs)
	return strconv.FormatInt(runnerID, 10) + "/" + systemID + "/" + strings.Join(pairs, ",")
}

// parseResumeKeyFields splits a raw resume key into runner ID, system ID, and key-value fields.
func parseResumeKeyFields(key string) (runnerID int64, systemID string, fields map[string]string, err error) {
	// Format: <runner-id>/<system-id>/<fields>
	firstSlash := strings.Index(key, "/")
	if firstSlash < 0 || firstSlash == 0 {
		return 0, "", nil, fmt.Errorf("invalid resume key: missing runner ID prefix")
	}

	runnerID, err = strconv.ParseInt(key[:firstSlash], 10, 64)
	if err != nil {
		return 0, "", nil, fmt.Errorf("invalid runner ID in resume key: %w", err)
	}

	afterRunnerID := key[firstSlash+1:]
	secondSlash := strings.Index(afterRunnerID, "/")
	if secondSlash < 0 {
		return 0, "", nil, fmt.Errorf("invalid resume key: missing system ID")
	}

	systemID = afterRunnerID[:secondSlash]
	rest := afterRunnerID[secondSlash+1:]
	fields = make(map[string]string)

	if rest == "" {
		return runnerID, systemID, fields, nil
	}

	for _, pair := range splitPairs(rest) {
		eqIdx := strings.Index(pair, "=")
		if eqIdx < 0 {
			continue
		}
		k := pair[:eqIdx]
		v := pair[eqIdx+1:]
		if unquoted, err := strconv.Unquote(v); err == nil {
			v = unquoted
		} else if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
			v = v[1 : len(v)-1]
		}
		fields[k] = v
	}

	return runnerID, systemID, fields, nil
}

func splitPairs(s string) []string {
	var pairs []string
	var current strings.Builder
	inQuotes := false

	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '"' {
			backslashes := 0
			for j := i - 1; j >= 0 && s[j] == '\\'; j-- {
				backslashes++
			}
			if backslashes%2 == 0 {
				inQuotes = !inQuotes
			}
		}
		if ch == ',' && !inQuotes {
			pairs = append(pairs, current.String())
			current.Reset()
			continue
		}
		current.WriteByte(ch)
	}
	if current.Len() > 0 {
		pairs = append(pairs, current.String())
	}

	return pairs
}
