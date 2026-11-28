//go:build windows

package ipc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Lazily-resolved DLL entries the x/sys/windows package does not wrap (CRUSH.md § 1 Failure
// Mode 4 — no CGO, NewLazySystemDLL only):
//   - kernel32!WaitNamedPipeW        ERROR_PIPE_BUSY reconnect pattern (docs/03 § 6.1)
//   - kernel32!ImpersonateNamedPipeClient — per-connection client audit
//   - advapi32!ConvertStringSecurityDescriptorToSecurityDescriptorW — the DACL that lets a
//     NON-elevated launcher forward to an ELEVATED primary (legacy installers ran the app
//     asInvoker; the pipe ACL must therefore grant Everyone read/write).
var (
	modKernel32 = windows.NewLazySystemDLL("kernel32.dll")
	modAdvapi32 = windows.NewLazySystemDLL("advapi32.dll")

	procWaitNamedPipeW                                       = modKernel32.NewProc("WaitNamedPipeW")
	procImpersonateNamedPipeClient                           = modAdvapi32.NewProc("ImpersonateNamedPipeClient")
	procConvertStringSecurityDescriptorToSecurityDescriptorW = modAdvapi32.NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW")
)

// procAvailable guards LazyProc.Call (which PANICS on a missing export) on exotic Windows builds.
func procAvailable(p *windows.LazyProc) bool {
	if err := p.Find(); err != nil {
		return false
	}
	return true
}

// pipeSDDL grants Everyone generic read+write on the pipe. The primary may run elevated (MSI
// custom actions invoke --register-shell-extension elevated); an AUTO-generated DACL would then
// reject the asInvoker shell-launcher client with ERROR_ACCESS_DENIED.
const pipeSDDL = "D:(A;;GA;;;WD)"

func osGetwd() (string, error) { return os.Getwd() }

// makePipeSecurity converts the SDDL into a SECURITY_ATTRIBUTES usable by CreateNamedPipe.
func makePipeSecurity() (*windows.SecurityAttributes, func(), error) {
	if !procAvailable(procConvertStringSecurityDescriptorToSecurityDescriptorW) {
		return nil, nil, errors.New("advapi32!ConvertStringSecurityDescriptorToSecurityDescriptorW unavailable")
	}
	var sd *windows.SECURITY_DESCRIPTOR
	var sddlLen = uint32(len(pipeSDDL))
	// SDDL_REVISION_1 = 1
	ret, _, err := procConvertStringSecurityDescriptorToSecurityDescriptorW.Call(
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(pipeSDDL))),
		uintptr(1),
		uintptr(unsafe.Pointer(&sd)),
		uintptr(unsafe.Pointer(&sddlLen)),
	)
	if ret == 0 {
		return nil, nil, fmt.Errorf("ConvertStringSecurityDescriptorToSecurityDescriptorW: %w", err)
	}
	attrs := &windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: sd,
		InheritHandle:      0,
	}
	free := func() { _, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(sd))) }
	return attrs, free, nil
}

// createPipeInstance creates one named-pipe instance. first=true applies
// FILE_FLAG_FIRST_PIPE_INSTANCE so a second primary cannot silently co-own the endpoint.
func createPipeInstance(path string, first bool) (windows.Handle, error) {
	attrs, free, err := makePipeSecurity()
	if err != nil {
		return windows.InvalidHandle, err
	}
	defer free()

	mode := uint32(windows.PIPE_ACCESS_DUPLEX | windows.FILE_FLAG_FIRST_PIPE_INSTANCE)
	if !first {
		mode = windows.PIPE_ACCESS_DUPLEX
	}
	h, err := windows.CreateNamedPipe(
		windows.StringToUTF16Ptr(path),
		mode,
		windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT,
		windows.PIPE_UNLIMITED_INSTANCES,
		64*1024, // output buffer
		64*1024, // input buffer
		0,       // default timeout
		attrs,
	)
	if err != nil {
		return windows.InvalidHandle, err
	}
	return h, nil
}

// pipeAcceptLoop runs the server side: create instance → connect → serve one request/response →
// disconnect → repeat, until closeCh fires. The FIRST instance creation error is reported on
// firstErr (synchronously to Start).
func pipeAcceptLoop(path string, closeCh chan struct{}, serve func(msg []byte) []byte, firstErr chan<- error) error {
	first := true
	for {
		select {
		case <-closeCh:
			return nil
		default:
		}

		h, err := createPipeInstance(path, first)
		if err != nil {
			if first && firstErr != nil {
				if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
					firstErr <- ErrPrimaryAlreadyRunning
				} else {
					firstErr <- err
				}
			}
			// Back off briefly to avoid a create-failure hot loop (resource pressure).
			select {
			case <-closeCh:
				return err
			case <-time.After(200 * time.Millisecond):
			}
			continue
		}
		if first && firstErr != nil {
			firstErr <- nil
		}
		first = false

		if err := waitClient(h, closeCh); err != nil {
			_ = windows.CloseHandle(h)
			if errors.Is(err, errClosed) {
				return nil
			}
			continue
		}
		go serveConnection(h, serve, closeCh)
	}
}

var errClosed = errors.New("pipe server closed")

// waitClient blocks in ConnectNamedPipe but wakes on Close via a poller: ConnectNamedPipe on a
// PIPE_WAIT handle cannot be interrupted, so we cancel by creating an orphan instance the server
// tears down — the connect call then fails and the loop exits through the closeCh check.
func waitClient(h windows.Handle, closeCh chan struct{}) error {
	done := make(chan error, 1)
	go func() {
		err := windows.ConnectNamedPipe(h, nil)
		if err != nil && errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
			err = nil // client beat us to it
		}
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-closeCh:
		// Unblock the pending ConnectNamedPipe with a dummy client.
		if dummy, derr := windows.CreateFile(windows.StringToUTF16Ptr(PipeName),
			windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil,
			windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0); derr == nil {
			_ = windows.CloseHandle(dummy)
		}
		<-done
		return errClosed
	}
}

// serveConnection handles exactly one client: read one newline-delimited JSON message, answer,
// disconnect. The OS thread is locked for the whole interaction so the Impersonate/Revert pair
// stays on one thread (Go goroutines migrate; impersonation is per-thread).
func serveConnection(h windows.Handle, serve func([]byte) []byte, closeCh chan struct{}) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	// Audit the client under impersonation (deliverable: Impersonate security pattern), then
	// revert before dispatching to application callbacks.
	client := impersonateClientSID(h)
	defer func() { _ = windows.RevertToSelf() }()

	msg, readErr := readOneMessage(h)
	var reply []byte
	if readErr != nil {
		reply = mustJSON(Response{OK: false, Error: readErr.Error()})
	} else {
		reply = serve(msg)
	}
	if client != "" && len(reply) > 0 {
		// Append nothing to the payload; the SID only reaches the primary's diagnostics via the
		// package logger hook below (kept off the wire protocol for stability).
		auditIPCClient(client)
	}
	if _, werr := writeAll(h, reply); werr != nil {
		// Client vanished mid-response — not an error worth surfacing.
	}
	_ = windows.FlushFileBuffers(h)
	_ = windows.DisconnectNamedPipe(h)
	_ = windows.CloseHandle(h)
}

func impersonateClientSID(h windows.Handle) string {
	if !procAvailable(procImpersonateNamedPipeClient) {
		return ""
	}
	r1, _, err := procImpersonateNamedPipeClient.Call(uintptr(h))
	if r1 == 0 {
		_ = err
		return ""
	}
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &token); err != nil {
		return ""
	}
	defer token.Close()
	tu, err := token.GetTokenUser()
	if err != nil {
		return ""
	}
	s := tu.User.Sid.String()
	if s == "" {
		return ""
	}
	return s
}

// readOneMessage accumulates bytes until the newline terminator, the size cap, or EOF
// (ERROR_BROKEN_PIPE / ERROR_NO_DATA).
func readOneMessage(h windows.Handle) ([]byte, error) {
	var buf []byte
	chunk := make([]byte, 8192)
	for {
		var n uint32
		err := windows.ReadFile(h, chunk, &n, nil)
		if n > 0 {
			for i := 0; i < int(n); i++ {
				if chunk[i] == '\n' {
					return buf, nil
				}
				buf = append(buf, chunk[i])
				if len(buf) > maxMessageBytes {
					return nil, ErrPayloadTooLarge
				}
			}
		}
		if err != nil {
			if errors.Is(err, windows.ERROR_BROKEN_PIPE) ||
				errors.Is(err, windows.ERROR_NO_DATA) ||
				errors.Is(err, io.EOF) {
				if len(buf) > 0 {
					return buf, nil // legacy-tolerant: no terminator, still a message
				}
				return nil, ErrPrimaryNotRunning
			}
			return nil, err
		}
		if n == 0 {
			if len(buf) > 0 {
				return buf, nil
			}
			return nil, ErrPrimaryNotRunning
		}
	}
}

func writeAll(h windows.Handle, data []byte) (int, error) {
	total := 0
	for total < len(data) {
		var n uint32
		if err := windows.WriteFile(h, data[total:], &n, nil); err != nil {
			return total, err
		}
		if n == 0 {
			return total, windows.ERROR_NO_DATA
		}
		total += int(n)
	}
	return total, nil
}

// pipeDialSend implements the client side with the ERROR_PIPE_BUSY reconnect pattern:
// CreateFile → on ERROR_PIPE_BUSY call WaitNamedPipeW(remaining budget) → retry, until the total
// deadline; ERROR_FILE_NOT_FOUND means no primary owns the pipe (ErrPrimaryNotRunning — the
// shell launcher reacts by spawning the main exe).
func pipeDialSend(path string, payload []byte, budget time.Duration, canceled func() bool) error {
	deadline := time.Now().Add(budget)
	lastErr := error(ErrPrimaryNotRunning)
	for {
		if canceled != nil && canceled() {
			return context.Canceled
		}
		h, err := windows.CreateFile(windows.StringToUTF16Ptr(path),
			windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil,
			windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
		if err == nil {
			_, werr := writeAll(h, payload)
			var replyErr error
			if werr == nil {
				_, replyErr = readOneMessage(h) // wait for the server's answer line
			}
			_ = windows.FlushFileBuffers(h)
			_ = windows.CloseHandle(h)
			if werr != nil {
				return werr
			}
			return replyErr
		}
		switch {
		case errors.Is(err, windows.ERROR_FILE_NOT_FOUND):
			// Pipe does not exist at all (no primary running yet): fail fast instead of
			// spinning at 100% CPU for the entire dialTimeout budget.
			return ErrPrimaryNotRunning
		case errors.Is(err, windows.ERROR_PIPE_BUSY):
			remaining := time.Until(deadline)
			if remaining <= 0 {
				return ErrPrimaryBusy
			}
			ms := uint32(remaining / time.Millisecond)
			if ms > 450 {
				ms = 450
			}
			if !procAvailable(procWaitNamedPipeW) {
				// No WaitNamedPipeW on this system: fall back to bounded sleep-retry.
				select {
				case <-time.After(time.Duration(ms) * time.Millisecond):
				}
				continue
			}
			r1, _, _ := procWaitNamedPipeW.Call(
				uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(path))), uintptr(ms))
			if r1 == 0 { // timed out on the wait itself
				if time.Now().Before(deadline) {
					continue
				}
				return ErrPrimaryBusy
			}
			lastErr = ErrPrimaryBusy
		case errors.Is(err, windows.ERROR_ACCESS_DENIED):
			return fmt.Errorf("IPC pipe access denied (elevated primary?): %w", err)
		default:
			return err
		}
		if time.Now().After(deadline) {
			return lastErr
		}
	}
}
