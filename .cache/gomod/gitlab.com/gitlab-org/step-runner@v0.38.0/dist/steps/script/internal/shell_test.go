package internal

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

type filePerm struct {
	path string
	mode os.FileMode
}

func TestFindShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("TestFindShell tests Unix shell paths that don't exist on Windows")
	}

	tests := []struct {
		name      string
		installed []filePerm
		expect    string
	}{
		{
			name:      "finds installed shell",
			installed: []filePerm{{"/usr/local/bin/bash", 0o755}},
			expect:    "/usr/local/bin/bash",
		},
		{
			name: "prioritizes shells with higher precedence",
			installed: []filePerm{
				{"/usr/bin/sh", 0o755},
				{"/bin/sh", 0o755},
			},
			expect: "/usr/bin/sh",
		},
		{
			name: "does not return a shell the user cannot execute",
			installed: []filePerm{
				{"/usr/bin/sh", 0o000},
				{"/bin/sh", 0o001},
			},
			expect: "/bin/sh",
		},
		{
			name: "does not return a shell that is a directory",
			installed: []filePerm{
				{"/usr/bin/sh/random-file", 0o755},
				{"/bin/sh", 0o755},
			},
			expect: "/bin/sh",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			baseDir := t.TempDir()

			for _, shell := range test.installed {
				err := os.MkdirAll(filepath.Join(baseDir, filepath.Dir(shell.path)), 0o755)
				require.NoError(t, err)

				file, err := os.OpenFile(filepath.Join(baseDir, shell.path), os.O_CREATE, shell.mode)
				require.NoError(t, err)
				require.NoError(t, file.Close())
			}

			found, err := findShellInDirectory(baseDir)
			require.NoError(t, err)
			require.Equal(t, test.expect, found)
		})
	}
}

func TestFindShell_Windows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("This test only runs on Windows")
	}

	_, err := FindShell()
	require.Error(t, err)
	require.Contains(t, err.Error(), "script steps are not supported on Windows")
}
