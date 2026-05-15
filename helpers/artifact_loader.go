package helpers

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
)

// DownloadArtifact fetches a job artifact and writes it to dest.
func DownloadArtifact(ctx context.Context, url, dest string) error {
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

// LoadArtifactMeta reads artifact metadata JSON from disk.
func LoadArtifactMeta(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var meta map[string]any
	err = json.Unmarshal(data, &meta)
	if err != nil {
		return nil, err
	}
	return meta, nil
}
