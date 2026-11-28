//go:build windows

package converter

import (
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// createNoWindow is the Win32 CREATE_NO_WINDOW flag (AGENTS.md §3.2 rule 1, docs/00 §11).
const createNoWindow = 0x08000000

// hiddenSysProcAttr reproduces the legacy ProcessStartInfo{CreateNoWindow: true} exactly:
//
//	&syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
//
// applied to EVERY spawned process (ffmpeg, gswin64c, soffice, COM helpers).
func hiddenSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
}

// jobHandle is an opaque uintptr shared by the generic runner; on Windows it is a
// windows.Handle to the kill-on-close Job Object (0 when unavailable).
type jobHandle = uintptr

// assignToKillOnCloseJob wraps the started child in a Job Object configured with
// JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE (docs/00 §11: "no orphaned encoder survives app exit").
// CreateJobObject → SetInformationJobObject(ASSIGN_LIMIT_KILL_ON_JOB_CLOSE) →
// AssignProcessToJobObject. Any step failing degrades to "no job" — the explicit
// cmd.Process.Kill on cancellation still terminates the direct child; only a crash between
// spawn steps could orphan a grandchild, matching the documented best effort.
func assignToKillOnCloseJob(p *os.Process) jobHandle {
	if p == nil {
		return 0
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
			LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
		},
	}
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(job)
		return 0
	}
	// AssignProcessToJobObject requires PROCESS_SET_QUOTA | PROCESS_TERMINATE on the process
	// handle (MSDN); os.Process keeps its handle private, so open a second one by PID.
	procHandle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(p.Pid))
	if err != nil {
		_ = windows.CloseHandle(job)
		return 0
	}
	err = windows.AssignProcessToJobObject(job, procHandle)
	_ = windows.CloseHandle(procHandle)
	if err != nil {
		_ = windows.CloseHandle(job)
		return 0
	}
	return uintptr(job)
}

// closeJobHandle terminates the whole process tree (KILL_ON_JOB_CLOSE) and releases the handle.
func closeJobHandle(h jobHandle) {
	if h != 0 {
		_ = windows.CloseHandle(windows.Handle(h))
	}
}
