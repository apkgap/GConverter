//go:build linux

package engine

import (
	"os"
	"syscall"
	"time"
)

func statAtime(st os.FileInfo) time.Time {
	if stx, ok := st.Sys().(*syscall.Stat_t); ok {
		return time.Unix(stx.Atim.Sec, stx.Atim.Nsec)
	}
	return st.ModTime()
}
