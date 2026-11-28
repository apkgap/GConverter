//go:build windows

package pathutil

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// Known-folder + drive-type probes via the same lazy-DLL idiom as internal/config (no CGO,
// CRUSH.md § 1 Failure Mode 4). golang.org/x/sys/windows v0.30.0 exports the FOLDERID GUIDs but
// not SHGetKnownFolderPath itself, so shell32 is bound directly.

var (
	modshell32               = windows.NewLazySystemDLL("shell32.dll")
	procSHGetKnownFolderPath = modshell32.NewProc("SHGetKnownFolderPath")
	modole32                 = windows.NewLazySystemDLL("ole32.dll")
	procCoTaskMemFree        = modole32.NewProc("CoTaskMemFree")
)

// driveCDROM == GetDriveTypeW return value 5 (DRIVE_CDROM).
const driveCDROM = 5

func knownFolderFromOS(f Folder) (string, bool) {
	var id *windows.KNOWNFOLDERID
	switch f {
	case FolderDocuments:
		id = windows.FOLDERID_Documents
	case FolderMusic:
		id = windows.FOLDERID_Music
	case FolderVideos:
		id = windows.FOLDERID_Videos
	case FolderPictures:
		id = windows.FOLDERID_Pictures
	default:
		return "", false
	}
	// SHGetKnownFolderPath(rfid, dwFlags, hToken, PWSTR* ppath): HRESULT in r0, path written
	// through the 4th argument. Declaring the out-param as *uint16 (not uintptr) keeps every
	// unsafe.Pointer conversion pointer-sourced so go vet's unsafeptr check stays quiet.
	var pathPtr *uint16
	r0, _, _ := procSHGetKnownFolderPath.Call(
		uintptr(unsafe.Pointer(id)), // REFKNOWNFOLDERID
		0,                           // no flags (default resolution: recent, includes OneDrive redirect)
		0,                           // current user token
		uintptr(unsafe.Pointer(&pathPtr)),
	)
	if r0 != 0 || pathPtr == nil {
		return "", false
	}
	defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(pathPtr)))
	s := windows.UTF16PtrToString(pathPtr)
	if s == "" {
		return "", false
	}
	return s, true
}

// isCDDrive answers GetDriveTypeW("X:\\") == DRIVE_CDROM. Ripper.CDDrive.GetCDDriveLetters()
// (the legacy source, a closed binary) is under the same Windows API — probing the single drive
// of the input path is equivalent to the legacy membership test
// (PathHelpers.cs:31-51) and cheaper.
func isCDDrive(letter byte) bool {
	root := string(rune(letter)) + `:\`
	rootPtr, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return false
	}
	return windows.GetDriveType(rootPtr) == driveCDROM
}
