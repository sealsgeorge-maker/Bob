package helpers

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
)

// maxCachePayloadBytes caps a single cache download so an attacker-controlled
// upstream cannot exhaust the runner's disk by serving an oversized response.
const maxCachePayloadBytes int64 = 2 * 1024 * 1024 * 1024 // 2 GiB

// FetchCache downloads a remote cache archive and writes it to disk.
func FetchCache(ctx context.Context, url, dest string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("build cache request %q: %w", url, err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("fetch cache %q: %w", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("fetch cache %q: unexpected status %d", url, resp.StatusCode)
	}

	f, err := os.Create(dest)
	if err != nil {
		return fmt.Errorf("create cache file %q: %w", dest, err)
	}
	defer f.Close()

	if _, err := io.Copy(f, io.LimitReader(resp.Body, maxCachePayloadBytes)); err != nil {
		return fmt.Errorf("write cache file %q: %w", dest, err)
	}
	return nil
}

// LoadCacheKey reads the cache key from the runner config.
func LoadCacheKey(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read cache key %q: %w", path, err)
	}
	return string(data), nil
}
