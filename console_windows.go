//go:build windows

package main

import (
	"os"

	"golang.org/x/sys/windows"
)

const attachParentProcess = 0x0FFFFFFFF // ATTACH_PARENT_PROCESS (Application.xaml.cs:55)

var (
	modK32            = windows.NewLazySystemDLL("kernel32.dll")
	procAttachConsole = modK32.NewProc("AttachConsole")
	procGetStdHandle  = modK32.NewProc("GetStdHandle")
)

// attachParentConsole executes the legacy P/Invoke of the same name (Application.xaml.cs:52-55,
// :88-89 — the v2.0.1 "standard output was not activated when started from command line" fix).
// A -H windowsgui build starts without a console, so os.Stdout is an invalid handle captured at
// startup; after attaching we RE-QUERY GetStdHandle and wrap the fresh handles. Failures return
// the process defaults (detached launches from Explorer simply lose the console mirror — exactly
// like the legacy failure mode).
func attachParentConsole() (stdout, stderr *os.File) {
	stdout, stderr = os.Stdout, os.Stderr
	if err := procAttachConsole.Find(); err != nil {
		return
	}
	r1, _, _ := procAttachConsole.Call(uintptr(attachParentProcess))
	if r1 == 0 {
		return // not launched from a console
	}
	if h, herr := stdHandle(uint32(windows.STD_OUTPUT_HANDLE)); herr == nil {
		if f := os.NewFile(uintptr(h), "stdout"); f != nil {
			stdout = f
		}
	}
	if h, herr := stdHandle(uint32(windows.STD_ERROR_HANDLE)); herr == nil {
		if f := os.NewFile(uintptr(h), "stderr"); f != nil {
			stderr = f
		}
	}
	return
}

func stdHandle(which uint32) (windows.Handle, error) {
	if ferr := procGetStdHandle.Find(); ferr != nil {
		return 0, ferr
	}
	r, _, _ := procGetStdHandle.Call(uintptr(which))
	if r == uintptr(windows.InvalidHandle) || r == 0 {
		return 0, errHandleUnavailable
	}
	return windows.Handle(r), nil
}

var errHandleUnavailable = &os.PathError{Op: "getstdhandle", Path: "console"}
