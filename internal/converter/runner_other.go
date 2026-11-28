//go:build !windows

package converter

import (
	"os"
	"syscall"
)

// hiddenSysProcAttr on non-Windows platforms: the CREATE_NO_WINDOW contract belongs to the
// Windows console subsystem; there is nothing to hide elsewhere, so attributes stay default while
// the package keeps compiling for tests and tooling (docs/00 cross-platform build rule).
func hiddenSysProcAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{} }

// jobHandle is an opaque placeholder on non-Windows (Job Objects are a Win32 concept).
type jobHandle = uintptr

// assignToKillOnCloseJob has no kernel equivalent off Windows; context-cancel kill remains.
func assignToKillOnCloseJob(p *os.Process) jobHandle { return 0 }

// closeJobHandle is the matching no-op.
func closeJobHandle(h jobHandle) {}
