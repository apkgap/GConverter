//go:build !windows

package engine

import (
	"os"
	"syscall"
)

// Non-Windows: POSIX has no creation time, so the UTC trio degrades to (mtime, atime) fidelity
// via UtimesNano — documented platform gap; the Windows SetFileTime path is the parity target.

func readTimestamps(path string) (timestampSource, error) {
	st, err := os.Stat(path)
	if err != nil {
		return timestampSource{}, err
	}
	m := st.ModTime()
	a := statAtime(st)
	return timestampSource{created: m, accessed: a, modified: m}, nil
}

func writeTimestamps(path string, src timestampSource) error {
	times := []syscall.Timespec{
		{Sec: src.accessed.Unix(), Nsec: int64(src.accessed.Nanosecond())},
		{Sec: src.modified.Unix(), Nsec: int64(src.modified.Nanosecond())},
	}
	return syscall.UtimesNano(path, times)
}
