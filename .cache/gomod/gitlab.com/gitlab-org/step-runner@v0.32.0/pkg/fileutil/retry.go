package fileutil

import (
	"os"
	"time"
)

const (
	// maxRemoveAttempts is the number of times to retry file/directory removal.
	// 4 attempts provides a balance between quick cleanup (< 1 second total wait)
	// and giving Windows enough time to release file handles (350ms max wait).
	// The exponential backoff pattern (50ms, 100ms, 200ms) gives progressively
	// more time for file handles to be released.
	maxRemoveAttempts = 4
)

// RetryRemoveAll attempts to remove a path with exponential backoff.
// This is useful on Windows where file handles may not be released immediately
// after closing files or terminating processes.
func RetryRemoveAll(path string) error {
	var lastErr error
	for attempt := 0; attempt < maxRemoveAttempts; attempt++ {
		if err := os.RemoveAll(path); err == nil {
			return nil
		} else {
			lastErr = err
		}
		if attempt < maxRemoveAttempts-1 {
			// Exponential backoff: 50ms, 100ms, 200ms
			time.Sleep(time.Duration(50*(1<<attempt)) * time.Millisecond)
		}
	}
	return lastErr
}
