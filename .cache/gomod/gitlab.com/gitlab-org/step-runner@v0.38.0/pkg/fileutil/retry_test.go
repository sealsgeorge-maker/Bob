package fileutil_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/fileutil"
)

func TestRetryRemoveAll(t *testing.T) {
	t.Run("successfully removes file on first attempt", func(t *testing.T) {
		tmpDir := t.TempDir()
		testFile := filepath.Join(tmpDir, "test.txt")
		require.NoError(t, os.WriteFile(testFile, []byte("test"), 0600))

		err := fileutil.RetryRemoveAll(testFile)
		require.NoError(t, err)

		_, err = os.Stat(testFile)
		require.True(t, os.IsNotExist(err))
	})

	t.Run("successfully removes directory on first attempt", func(t *testing.T) {
		tmpDir := t.TempDir()
		testDir := filepath.Join(tmpDir, "testdir")
		require.NoError(t, os.Mkdir(testDir, 0755))
		require.NoError(t, os.WriteFile(filepath.Join(testDir, "file.txt"), []byte("test"), 0600))

		err := fileutil.RetryRemoveAll(testDir)
		require.NoError(t, err)

		_, err = os.Stat(testDir)
		require.True(t, os.IsNotExist(err))
	})

	t.Run("succeeds when path does not exist", func(t *testing.T) {
		tmpDir := t.TempDir()
		nonExistentPath := filepath.Join(tmpDir, "does-not-exist")

		err := fileutil.RetryRemoveAll(nonExistentPath)
		require.NoError(t, err)
	})

	t.Run("returns error after max attempts if path cannot be removed", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			// Windows-specific test: keep file open to prevent deletion
			tmpDir := t.TempDir()
			testFile := filepath.Join(tmpDir, "locked.txt")

			f, err := os.Create(testFile)
			require.NoError(t, err)
			defer func() { _ = f.Close() }()

			_, err = f.WriteString("test")
			require.NoError(t, err)

			// Try to remove file while it's still open
			err = fileutil.RetryRemoveAll(testFile)
			require.Error(t, err)
			require.Contains(t, err.Error(), "being used by another process")
			return
		}

		// Unix test: use chmod to prevent deletion
		if os.Getuid() == 0 {
			t.Skip("Cannot test permission errors when running as root")
		}

		tmpDir := t.TempDir()
		testDir := filepath.Join(tmpDir, "readonly")
		require.NoError(t, os.Mkdir(testDir, 0755))
		testFile := filepath.Join(testDir, "file.txt")
		require.NoError(t, os.WriteFile(testFile, []byte("test"), 0600))

		// Make parent directory read-only (cannot delete files within it)
		require.NoError(t, os.Chmod(testDir, 0444))
		defer func() { _ = os.Chmod(testDir, 0755) }()

		err := fileutil.RetryRemoveAll(testFile)
		require.Error(t, err)
		require.Contains(t, err.Error(), "permission denied")
	})

	t.Run("removes empty directory", func(t *testing.T) {
		tmpDir := t.TempDir()
		testDir := filepath.Join(tmpDir, "emptydir")
		require.NoError(t, os.Mkdir(testDir, 0755))

		err := fileutil.RetryRemoveAll(testDir)
		require.NoError(t, err)

		_, err = os.Stat(testDir)
		require.True(t, os.IsNotExist(err))
	})

	t.Run("removes directory with nested files and subdirectories", func(t *testing.T) {
		tmpDir := t.TempDir()
		testDir := filepath.Join(tmpDir, "nested")
		subDir := filepath.Join(testDir, "subdir")
		require.NoError(t, os.MkdirAll(subDir, 0755))
		require.NoError(t, os.WriteFile(filepath.Join(testDir, "file1.txt"), []byte("test1"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(subDir, "file2.txt"), []byte("test2"), 0600))

		err := fileutil.RetryRemoveAll(testDir)
		require.NoError(t, err)

		_, err = os.Stat(testDir)
		require.True(t, os.IsNotExist(err))
	})
}
