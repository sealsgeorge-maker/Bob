package common

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// EnvironmentKey is the on-the-wire identity of a suspended environment.
// Format: <runner-id>/<system-id>/<url-encoded-query-string>
type EnvironmentKey struct {
	RunnerID int64
	SystemID string
	Fields   url.Values
}

func (k EnvironmentKey) String() string {
	return fmt.Sprintf("%d/%s/%s", k.RunnerID, url.PathEscape(k.SystemID), k.Fields.Encode())
}

func ParseEnvironmentKey(s string) (EnvironmentKey, error) {
	parts := strings.SplitN(s, "/", 3)
	if len(parts) != 3 {
		return EnvironmentKey{}, fmt.Errorf("invalid environment key: expected at least two '/' separators")
	}

	runnerID, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return EnvironmentKey{}, fmt.Errorf("invalid runner ID in environment key: %w", err)
	}
	if runnerID <= 0 {
		return EnvironmentKey{}, fmt.Errorf("invalid runner ID in environment key: must be positive")
	}

	systemID, err := url.PathUnescape(parts[1])
	if err != nil {
		return EnvironmentKey{}, fmt.Errorf("environment key: invalid system ID encoding: %w", err)
	}
	if systemID == "" {
		return EnvironmentKey{}, fmt.Errorf("environment key: system ID is empty")
	}

	fields := url.Values{}
	if parts[2] != "" {
		fields, err = url.ParseQuery(parts[2])
		if err != nil {
			return EnvironmentKey{}, fmt.Errorf("invalid environment key fields: %w", err)
		}
	}

	return EnvironmentKey{
		RunnerID: runnerID,
		SystemID: systemID,
		Fields:   fields,
	}, nil
}
