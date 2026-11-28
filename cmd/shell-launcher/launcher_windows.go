//go:build windows

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/apkgap/gconverter/internal/ipc"
)

func contextBackground() context.Context { return context.Background() }

// goAppKey is this app's own HKCU settings key (internal/shell writes Path there on Register);
// legacyAppKey is the PRE-rebrand key, READ here as a last-resort fallback only — this launcher
// never writes any registry value anywhere.
const (
	goAppKey     = `Software\GConverter`
	legacyAppKey = `Software\FileConverter`
)

// resolveMainExe picks the GUI executable a verb must spawn: the HKCU\Software\GConverter "Path"
// value (written by internal/shell on Register), then the FC_MAIN_EXE env override, then
// gconverter.exe next to the launcher (dev layouts), then — READ-ONLY — the legacy
// HKCU\Software\FileConverter "Path" (a migrated machine's pointer to an existing install, docs/02
// § 1.2). pickMainExe skips values that do not exist or point back at a launcher (a Path that
// references a launcher binary must never be spawned here — it would loop verb→launcher→
// launcher→…).
func resolveMainExe() (string, error) {
	self := ""
	if p, err := os.Executable(); err == nil {
		self = p
	}
	sibling := ""
	if self != "" {
		sibling = filepath.Join(filepath.Dir(self), "gconverter.exe")
	}
	if v := pickMainExe(readGoPath(), os.Getenv("FC_MAIN_EXE"), sibling, readLegacyPath(), self, fileExistsAt); v != "" {
		return v, nil
	}
	return "", &noExeError{}
}

// readGoPath returns HKCU\Software\GConverter "Path" ("" when absent/unreadable).
func readGoPath() string {
	if k, err := registry.OpenKey(registry.CURRENT_USER, goAppKey, registry.READ); err == nil {
		v, _, verr := k.GetStringValue("Path")
		k.Close()
		if verr == nil {
			return v
		}
	}
	return ""
}

// readLegacyPath READS (never writes) the legacy HKCU\Software\FileConverter "Path" — the
// fallback install locator for machines migrated from the pre-rebrand build / legacy MSI.
func readLegacyPath() string {
	if k, err := registry.OpenKey(registry.CURRENT_USER, legacyAppKey, registry.READ); err == nil {
		v, _, verr := k.GetStringValue("Path")
		k.Close()
		if verr == nil {
			return v
		}
	}
	return ""
}

type noExeError struct{}

func (noExeError) Error() string {
	return "Can't retrieve the GConverter executable path. You should try to reinstall the application."
}

// spawnDetached starts the GUI exe hidden and returns WITHOUT waiting (fire-and-forget keeps the
// verb under budget). CREATE_NO_WINDOW + HideWindow per AGENTS.md § 3.2.1; the GUI exe itself is
// a windowsgui binary so no console would attach anyway — the flags make the guarantee absolute.
func spawnDetached(exe string, args []string) int {
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000, // CREATE_NO_WINDOW
	}
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		launcherDebugf("spawn failed: %v", err)
		return 1
	}
	go func() {
		// Reap the process handle so the child never becomes a zombie in this short-lived
		// process; we deliberately do NOT wait before exiting the launcher itself.
		_ = cmd.Wait()
	}()
	return 0
}

const coldStartMutexName = `Local\GConverterColdStartMutex`

// acquireColdStartMutex serializes parallel cold-start Explorer launcher invocations so only the
// first process spawns gconverter.exe while sibling launchers wait briefly and forward over IPC.
func acquireColdStartMutex() func() {
	namePtr, err := windows.UTF16PtrFromString(coldStartMutexName)
	if err != nil {
		return func() {}
	}
	h, err := windows.CreateMutex(nil, false, namePtr)
	if err != nil && h == 0 {
		return func() {}
	}
	st, werr := windows.WaitForSingleObject(h, 10000) // 10s cap
	if werr != nil || (st != windows.WAIT_OBJECT_0 && st != uint32(windows.WAIT_ABANDONED)) {
		_ = windows.CloseHandle(h)
		return func() {}
	}
	return func() {
		_ = windows.ReleaseMutex(h)
		_ = windows.CloseHandle(h)
	}
}

// waitForPrimaryPipe polls \\.\pipe\GConverterIPC until the newly spawned primary binds it.
func waitForPrimaryPipe(budget time.Duration) {
	deadline := time.Now().Add(budget)
	f := ipc.NewLocalForwarder()
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		err := f.Ping(ctx)
		cancel()
		if err == nil {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
}
