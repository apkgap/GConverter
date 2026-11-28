//go:build !windows

package main

import "os"

// attachParentConsole is a Windows no-op elsewhere: the legacy AttachConsole P/Invoke has no
// counterpart; the process streams are returned as-is.
func attachParentConsole() (stdout, stderr *os.File) {
	return os.Stdout, os.Stderr
}
