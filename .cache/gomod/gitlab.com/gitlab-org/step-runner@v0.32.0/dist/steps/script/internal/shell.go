package internal

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

var searchPaths = []string{
	"/usr/local/bin/bash",
	"/usr/bin/bash",
	"/bin/bash",
	"/usr/local/bin/sh",
	"/usr/bin/sh",
	"/bin/sh",
}

func FindShell() (string, error) {
	// TODO: Add Windows support for script steps. This will require detecting
	// available shells (bash via Git Bash/WSL, cmd.exe, PowerShell) and handling
	// shell-specific script syntax differences.
	if runtime.GOOS == "windows" {
		return "", fmt.Errorf("script steps are not supported on Windows")
	}
	return findShellInDirectory("/")
}

func findShellInDirectory(dir string) (string, error) {
	for _, searchPath := range searchPaths {
		executable, err := isExecutable(filepath.Join(dir, searchPath))
		if err != nil {
			return "", fmt.Errorf("find shell: %w", err)
		}

		if executable {
			return searchPath, nil
		}
	}

	return "", nil
}

func isExecutable(file string) (bool, error) {
	info, err := os.Stat(file)

	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	return info.Mode().IsRegular() && info.Mode()&0o111 != 0, nil
}
