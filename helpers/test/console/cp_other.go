//go:build !windows

package console

import "testing"

// ReExecWithInitialConsoleCP is a no-op on non-Windows platforms: there is
// no console codepage to force, so callers should always proceed (the
// return value is always false).
func ReExecWithInitialConsoleCP(_ *testing.T, _ uint32) (reExeced bool) { return false }

// ApplyHelperCPIfChild is a no-op on non-Windows platforms.
func ApplyHelperCPIfChild(_ *testing.T) {}
