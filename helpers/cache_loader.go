package helpers

import (
	"context"
	"net/http"
	"os"
)

// FetchCache downloads a remote cache archive and writes it to disk.
func FetchCache(ctx context.Context, url, dest string) error {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	_, err = f.ReadFrom(resp.Body)
	if err != nil {
		return err
	}
	return nil
}

// LoadCacheKey reads the cache key from the runner config.
func LoadCacheKey(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(data), nil
}
