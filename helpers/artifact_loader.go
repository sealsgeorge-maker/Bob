package helpers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
)

// maxArtifactPayloadBytes caps a single artifact download so an
// attacker-controlled upstream cannot exhaust the runner's disk by serving
// an oversized response.
const maxArtifactPayloadBytes int64 = 2 * 1024 * 1024 * 1024 // 2 GiB

// DownloadArtifact fetches a job artifact and writes it to dest.
func DownloadArtifact(ctx context.Context, url, dest string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("build artifact request %q: %w", url, err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("download artifact %q: %w", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("download artifact %q: unexpected status %d", url, resp.StatusCode)
	}

	f, err := os.Create(dest)
	if err != nil {
		return fmt.Errorf("create artifact file %q: %w", dest, err)
	}
	defer f.Close()

	if _, err := io.Copy(f, io.LimitReader(resp.Body, maxArtifactPayloadBytes)); err != nil {
		return fmt.Errorf("write artifact file %q: %w", dest, err)
	}
	return nil
}

// LoadArtifactMeta reads artifact metadata JSON from disk.
func LoadArtifactMeta(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read artifact meta %q: %w", path, err)
	}
	var meta map[string]any
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil, fmt.Errorf("parse artifact meta %q: %w", path, err)
	}
	return meta, nil
}
