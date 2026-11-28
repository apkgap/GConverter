//go:build windows

package config

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

// golang.org/x/sys/windows v0.30.0 only wraps RegOpenKeyEx/RegQueryValueEx/RegCloseKey, so the
// writer entry points are bound lazily from advapi32.dll (the CRUSH.md § 1 pure-syscall rule —
// no CGO, no extra dependency).
var (
	modadvapi32        = windows.NewLazySystemDLL("advapi32.dll")
	procRegCreateKeyEx = modadvapi32.NewProc("RegCreateKeyExW")
	procRegSetValueEx  = modadvapi32.NewProc("RegSetValueExW")
	procRegDeleteTree  = modadvapi32.NewProc("RegDeleteTreeW")
)

const (
	regOptionNonVolatile = 0
)

// hkcuGetString reads a REG_SZ/REG_EXPAND_SZ value under HKCU\subkey. Every non-string type maps
// to "absent" (the legacy `GetValue(name) as string` returns null for DWORD, BINARY, MULTI_SZ
// and every other non-string type — PROGRESS open
// issue #6). A missing key or value is ("", false, nil), deliberately NOT an exception like the
// legacy throw, because the Go port treats a fresh install as "no registry entry yet".
func hkcuGetString(subkey, value string) (string, bool, error) {
	sp, err := windows.UTF16PtrFromString(subkey)
	if err != nil {
		return "", false, err
	}
	var key windows.Handle
	if err := windows.RegOpenKeyEx(windows.HKEY_CURRENT_USER, sp, 0,
		windows.KEY_READ|windows.KEY_WOW64_64KEY, &key); err != nil {
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
			return "", false, nil
		}
		return "", false, err
	}
	defer windows.RegCloseKey(key)

	vp, err := windows.UTF16PtrFromString(value)
	if err != nil {
		return "", false, err
	}
	buf := make([]uint16, 1024)
	size := uint32(len(buf)) * 2 // bytes
	var typ uint32
	if err := windows.RegQueryValueEx(key, vp, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &size); err != nil {
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
			return "", false, nil
		}
		return "", false, err
	}
	if typ != windows.REG_SZ && typ != windows.REG_EXPAND_SZ {
		return "", false, nil // `as string` ⇒ null ⇒ absent
	}
	n := int(size / 2)
	if n > len(buf) {
		n = len(buf)
	}
	return windows.UTF16ToString(buf[:n]), true, nil
}

// hkcuSetString creates the subkey when missing and writes a REG_SZ value.
func hkcuSetString(subkey, value, data string) error {
	sp, err := windows.UTF16PtrFromString(subkey)
	if err != nil {
		return err
	}
	var key windows.Handle
	r0, _, _ := procRegCreateKeyEx.Call(
		uintptr(windows.HKEY_CURRENT_USER),
		uintptr(unsafe.Pointer(sp)),
		0,
		0,
		regOptionNonVolatile,
		uintptr(windows.KEY_SET_VALUE|windows.KEY_WOW64_64KEY),
		0,
		uintptr(unsafe.Pointer(&key)),
		0,
	)
	if r0 != 0 {
		return windows.Errno(r0)
	}
	defer windows.RegCloseKey(key)

	vp, err := windows.UTF16PtrFromString(value)
	if err != nil {
		return err
	}
	utf16 := windows.StringToUTF16(data) // trailing NUL included, like SetValue(name, string)
	r0, _, _ = procRegSetValueEx.Call(
		uintptr(key),
		uintptr(unsafe.Pointer(vp)),
		0,
		uintptr(windows.REG_SZ),
		uintptr(unsafe.Pointer(&utf16[0])),
		uintptr(len(utf16)*2),
	)
	if r0 != 0 {
		return windows.Errno(r0)
	}
	return nil
}

// hkcuDeleteSubkey removes the whole subkey tree (test cleanup; also usable by an uninstaller
// path in Worker C's shell package via its own API — this one stays unexported here).
func hkcuDeleteSubkey(subkey string) error {
	sp, err := windows.UTF16PtrFromString(subkey)
	if err != nil {
		return err
	}
	r0, _, _ := procRegDeleteTree.Call(
		uintptr(windows.HKEY_CURRENT_USER),
		uintptr(unsafe.Pointer(sp)),
	)
	if r0 != 0 && windows.Errno(r0) != windows.ERROR_FILE_NOT_FOUND {
		return windows.Errno(r0)
	}
	return nil
}
