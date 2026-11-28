//go:build !windows

package ipc

import "time"

// The named-pipe transport is Windows-specific (docs/00 § 6: this is a Windows shell product;
// CRUSH.md locks the syscall surface to golang.org/x/sys/windows). On other platforms the
// package still builds so coalescer/parser unit tests can run anywhere; every transport call
// fails fast with ErrUnsupportedPlatform, which callers treat like ErrPrimaryNotRunning (the
// Wails single-instance channel remains the normative forwarding route).

func osGetwd() (string, error) {
	return "", ErrUnsupportedPlatform
}

func pipeAcceptLoop(_ string, _ chan struct{}, _ func(msg []byte) []byte, firstErr chan<- error) error {
	if firstErr != nil {
		select {
		case firstErr <- ErrUnsupportedPlatform:
		default:
		}
	}
	return ErrUnsupportedPlatform
}

func pipeDialSend(_ string, _ []byte, _ time.Duration, canceled func() bool) error {
	if canceled != nil && canceled() {
		return ErrUnsupportedPlatform
	}
	return ErrUnsupportedPlatform
}
