package plugin

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

type cursorStore struct {
	path string
}

func newCursorStore(config *common.RunnerConfig) *cursorStore {
	hashInput := fmt.Sprintf("%s-%s", config.URL, config.Token)
	hash := sha256.Sum256([]byte(hashInput))
	runnerID := hex.EncodeToString(hash[:])[:12]

	dir := filepath.Join(os.TempDir(), "gitlab-runner-state")
	_ = os.MkdirAll(dir, 0700)

	return &cursorStore{
		path: filepath.Join(dir, fmt.Sprintf("plugin_cursor_%s.txt", runnerID)),
	}
}

func (s *cursorStore) Load() (uint64, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, fmt.Errorf("failed to read cursor file: %w", err)
	}

	val := strings.TrimSpace(string(data))
	if val == "" {
		return 0, nil
	}

	cursor, err := strconv.ParseUint(val, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid cursor data: %w", err)
	}

	return cursor, nil
}

func (s *cursorStore) Save(cursor uint64) error {
	tempPath := s.path + ".tmp"
	data := []byte(strconv.FormatUint(cursor, 10))

	if err := os.WriteFile(tempPath, data, 0600); err != nil {
		return fmt.Errorf("failed to write temp cursor file: %w", err)
	}

	if err := os.Rename(tempPath, s.path); err != nil {
		_ = os.Remove(tempPath) 
		return fmt.Errorf("failed to save cursor file: %w", err)
	}

	return nil
}
