//go:build darwin || freebsd || netbsd || openbsd || dragonfly

package engine

import (
	"os"
	"syscall"
	"time"
)

func statAtime(st os.FileInfo) time.Time {
	if stx, ok := st.Sys().(*syscall.Stat_t); ok {
		return time.Unix(stx.Atimespec.Sec, stx.Atimespec.Nsec)
	}
	return st.ModTime()
}
