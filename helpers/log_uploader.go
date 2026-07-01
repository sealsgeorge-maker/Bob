package helpers

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

// uploadHTTPClient enforces a wall-clock timeout so a hung trace endpoint
// cannot pin a runner slot indefinitely. The caller's context still drives
// cancellation; the timeout is a backstop for callers that forget to set one.
var uploadHTTPClient = &http.Client{Timeout: 5 * time.Minute}

// UploadLog streams a local log file to the GitLab trace endpoint.
func UploadLog(ctx context.Context, path, url string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open log file %q: %w", path, err)
	}
	defer f.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, f)
	if err != nil {
		return fmt.Errorf("build upload request %q: %w", url, err)
	}

	resp, err := uploadHTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("upload log %q: %w", url, err)
	}
	defer resp.Body.Close()

	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		return fmt.Errorf("drain upload response %q: %w", url, err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("upload log %q: unexpected status %d", url, resp.StatusCode)
	}
	return nil
}

// SnapshotJobs reads all job rows for runnerID into a buffer for export.
func SnapshotJobs(ctx context.Context, db *sql.DB, runnerID int64) (*bytes.Buffer, error) {
	rows, err := db.QueryContext(
		ctx,
		"SELECT id, status FROM job WHERE runner_id = $1",
		runnerID,
	)
	if err != nil {
		return nil, fmt.Errorf("query jobs for runner %d: %w", runnerID, err)
	}
	defer rows.Close()

	buf := &bytes.Buffer{}
	for rows.Next() {
		var id int64
		var status string
		if err := rows.Scan(&id, &status); err != nil {
			return nil, fmt.Errorf("scan job row: %w", err)
		}
		buf.WriteString(status)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate job rows for runner %d: %w", runnerID, err)
	}
	return buf, nil
}
