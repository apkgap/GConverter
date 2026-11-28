//go:build windows

package main

import (
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	modKernel                    = windows.NewLazySystemDLL("kernel32.dll")
	procGetUserDefaultLocaleName = modKernel.NewProc("GetUserDefaultLocaleName")
)

// systemLocaleName asks the OS for the user UI culture ("th-TH", …) the way .NET's
// CurrentUICulture did before the satellite scan (docs/03 § 5.3). Empty string on any failure —
// the detection chain then falls back to "en".
func systemLocaleName() string {
	if err := procGetUserDefaultLocaleName.Find(); err != nil {
		return ""
	}
	buf := make([]uint16, 85) // LOCALE_NAME_MAX_LENGTH
	r1, _, _ := procGetUserDefaultLocaleName.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if r1 == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

// officeInstalled probes the legacy application registry shape exactly like Helpers.cs:275-319:
// HKLM then HKCU Software\Microsoft\Windows\CurrentVersion\App Paths\<app>.exe with a non-empty
// default value.
func officeInstalled(app string) bool {
	exe := map[string]string{
		"Word":       "winword.exe",
		"Excel":      "excel.exe",
		"PowerPoint": "powerpnt.exe",
	}[app]
	if exe == "" {
		return false
	}
	for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
		k, err := registry.OpenKey(root,
			`Software\Microsoft\Windows\CurrentVersion\App Paths\`+exe, registry.READ)
		if err != nil {
			continue
		}
		v, _, verr := k.GetStringValue("")
		k.Close()
		if verr == nil && strings.TrimSpace(v) != "" {
			return true
		}
	}
	return false
}
