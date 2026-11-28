//go:build windows

package engine

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows path: full UTC trio fidelity (creation + access + write) via SetFileTime, exactly
// matching the legacy File.Set*TimeUtc trio (docs/01 §5.4). A 100 ns FILETIME round-trip is
// bit-precise; the test suite asserts it.

func readTimestamps(path string) (timestampSource, error) {
	var src timestampSource
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return src, err
	}
	h, err := windows.CreateFile(p, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return src, err
	}
	defer windows.CloseHandle(h)
	var creation, lastAccess, lastWrite windows.Filetime
	if err := windows.GetFileTime(h, &creation, &lastAccess, &lastWrite); err != nil {
		return src, err
	}
	src.created = filetimeToUTC(creation)
	src.accessed = filetimeToUTC(lastAccess)
	src.modified = filetimeToUTC(lastWrite)
	return src, nil
}

func writeTimestamps(path string, src timestampSource) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	c := utcToFiletime(src.created)
	a := utcToFiletime(src.accessed)
	m := utcToFiletime(src.modified)
	return windows.SetFileTime(h, &c, &a, &m)
}

// FILETIME epoch: 1601-01-01 UTC, 100 ns units (unixToNTSEpochDiff = 11644473600 s).
const unixToNTSEpochDiffS = 11644473600

func filetimeToUTC(ft windows.Filetime) time.Time {
	ns := int64(ft.HighDateTime)<<32 | int64(ft.LowDateTime)
	unix := ns/10_000_000 - unixToNTSEpochDiffS
	rem := ns % 10_000_000
	if rem < 0 {
		rem += 10_000_000
		unix--
	}
	return time.Unix(unix, rem*100).UTC()
}

func utcToFiletime(t time.Time) windows.Filetime {
	ns := (t.Unix()+unixToNTSEpochDiffS)*10_000_000 + int64(t.Nanosecond())/100
	return windows.Filetime{
		LowDateTime:  uint32(ns & 0xFFFFFFFF),
		HighDateTime: uint32(ns >> 32),
	}
}

var _ = unsafe.Pointer(nil)
