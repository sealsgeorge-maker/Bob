package bldr

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

var projectDir string
var projectDirOnce sync.Once

type ProjectBuilder struct {
	t *testing.T
}

func Project(t *testing.T) *ProjectBuilder {
	return &ProjectBuilder{
		t: t,
	}
}

// Binary returns a path to a binary (.exe, or not) relative to the project dir
func (p *ProjectBuilder) Binary(projectPath string) string {
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}

	return p.Resource(projectPath + ext)
}

// Resource returns a path to the resource relative to the project dir
func (p *ProjectBuilder) Resource(projectPath string) string {
	fullPath := filepath.Join(p.RootDir(), projectPath)

	_, err := os.Stat(fullPath)
	require.NoError(p.t, err, "resource %q not found", projectPath)

	return fullPath
}

// RootDir walks up the directory tree looking for a LICENSE file
func (p *ProjectBuilder) RootDir() string {
	projectDirOnce.Do(func() {
		dir, err := os.Getwd()
		require.NoError(p.t, err)

		for {
			licensePath := filepath.Join(dir, "LICENSE")
			if _, err := os.Stat(licensePath); err == nil {
				projectDir = dir
				break
			}

			parent := filepath.Dir(dir)
			if parent == dir {
				// Reached filesystem root without finding LICENSE
				require.Fail(p.t, "LICENSE file not found in any parent directory")
			}
			dir = parent
		}
	})

	return projectDir
}
