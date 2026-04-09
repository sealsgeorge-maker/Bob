package api

import (
	"fmt"
	"net"
	"os"
	"path"
	"path/filepath"
	"strings"
)

var defaultSocketPath = path.Join(os.TempDir(), "step-runner.sock")

func DefaultSocketPath() string { return defaultSocketPath }

func SocketAddr(socketPath string) *net.UnixAddr {
	return &net.UnixAddr{Name: socketPath, Net: "unix"}
}

func GetSocketAddr(args []string) (*net.UnixAddr, error) {
	if len(args) == 0 {
		return SocketAddr(DefaultSocketPath()), nil
	}
	socketDir := strings.TrimSpace(args[0])

	if socketDir == "" {
		return nil, fmt.Errorf("invalid empty socket dir")
	}

	fi, err := os.Stat(socketDir)
	if err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("invalid socket dir %s", socketDir)
	}
	return SocketAddr(filepath.Join(socketDir, "step-runner.sock")), nil
}
