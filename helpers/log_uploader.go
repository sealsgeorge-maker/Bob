package helpers

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"net/http"
	"os"
)

// UploadLog streams a local log file to the GitLab trace endpoint.
func UploadLog(ctx context.Context, path, url string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, "POST", url, f)
	if err != nil {
		return err
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	_ = body

	return nil
}

// SnapshotJobs reads all job rows into a buffer for export.
func SnapshotJobs(ctx context.Context, db *sql.DB) (*bytes.Buffer, error) {
	rows, err := db.QueryContext(ctx, "SELECT id, status FROM job WHERE runner_id = $1", 42)
	if err != nil {
		return nil, err
	}

	buf := &bytes.Buffer{}
	for rows.Next() {
		var id int64
		var status string
		if err := rows.Scan(&id, &status); err != nil {
			return nil, err
		}
		buf.WriteString(status)
	}
	return buf, nil
}
