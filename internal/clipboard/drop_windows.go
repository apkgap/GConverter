//go:build windows

package clipboard

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Win32 constants (winuser.h / heapapi.h). CF_HDROP is one of the standard registered
// clipboard formats (value 15), so no RegisterClipboardFormat call is needed; the payload it
// names is an HGLOBAL holding a DROPFILES block followed by the file-name list.
const (
	gmemMoveable = 0x0002
	gmemZeroInit = 0x0040
	cfHDrop      = 15

	// DROPFILES header size for fWide=true: sizeof(DROPFILES) = 20 bytes
	// { DWORD pFiles; LONG pt.x; LONG pt.y; BOOL fNC; BOOL fWide; } — the list starts at
	// offset pFiles. This is the exact block System.Windows.Forms emits for SetFileDropList.
	dropFilesHeaderSize = 20
)

// dropFiles mirrors WinUser.h DROPFILES.
type dropFiles struct {
	pFiles uint32
	x      int32
	y      int32
	fNC    int32
	fWide  int32
}

var (
	modUser32   = windows.NewLazySystemDLL("user32.dll")
	modKernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procOpenClipboard    = modUser32.NewProc("OpenClipboard")
	procEmptyClipboard   = modUser32.NewProc("EmptyClipboard")
	procSetClipboardData = modUser32.NewProc("SetClipboardData")
	procCloseClipboard   = modUser32.NewProc("CloseClipboard")
	procGlobalAlloc      = modKernel32.NewProc("GlobalAlloc")
	procGlobalLock       = modKernel32.NewProc("GlobalLock")
	procGlobalUnlock     = modKernel32.NewProc("GlobalUnlock")
	procGlobalFree       = modKernel32.NewProc("GlobalFree")
)

// clipboardMu serializes our own goroutines (the legacy used one dedicated STA thread per
// batch; the engine fires exactly one writer, but the mutex keeps the package safe for
// concurrent callers). OpenClipboard must pair with CloseClipboard ON THE SAME OS THREAD —
// hence runtime.LockOSThread in WriteFileDropList (the COM/STA affinity note of docs/01 §5.5).
var clipboardMu sync.Mutex

// New returns the Windows CF_HDROP implementation of domain.ClipboardAPI.
func New() *Clip { return &Clip{} }

// Clip is stateless (the clipboard itself is the state).
type Clip struct{}

// WriteFileDropList copies the given file paths to the Windows clipboard as a CF_HDROP drop
// list. Empty lists are a silent success (the legacy caller guards files.Count > 0).
func (c *Clip) WriteFileDropList(paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	payload, err := buildHDropPayload(paths)
	if err != nil {
		return err
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	clipboardMu.Lock()
	defer clipboardMu.Unlock()

	r1, _, e1 := procOpenClipboard.Call(0)
	if r1 == 0 {
		return fmt.Errorf("OpenClipboard: %w", lastErr(e1))
	}
	defer procCloseClipboard.Call(0)

	if _, _, e1 := procEmptyClipboard.Call(0); e1 != nil {
		return fmt.Errorf("EmptyClipboard: %w", lastErr(e1))
	}

	hMem, _, e1 := procGlobalAlloc.Call(gmemMoveable|gmemZeroInit, uintptr(len(payload)))
	if hMem == 0 {
		return fmt.Errorf("GlobalAlloc: %w", lastErr(e1))
	}
	addr, _, e1 := procGlobalLock.Call(hMem)
	if addr == 0 {
		procGlobalFree.Call(hMem)
		return fmt.Errorf("GlobalLock: %w", lastErr(e1))
	}
	copy(unsafe.Slice((*byte)(rawPtr(addr)), len(payload)), payload)
	procGlobalUnlock.Call(hMem)

	// NULL hwnd owner (second arg is the format; ownership for messages stays with the
	// clipboard chain — WinForms SetFileDropList semantics). On success the clipboard owns
	// hMem: it must NEVER be freed again (Win32 contract).
	r2, _, e1 := procSetClipboardData.Call(cfHDrop, hMem)
	if r2 == 0 {
		procGlobalFree.Call(hMem)
		return fmt.Errorf("SetClipboardData(CF_HDROP): %w", lastErr(e1))
	}
	return nil
}

// buildHDropPayload renders DROPFILES{pFiles:20, fWide:true} + the UTF-16 path list terminated
// by a second null (the documented double-null list layout).
func buildHDropPayload(paths []string) ([]byte, error) {
	if len(paths) == 0 {
		return nil, errors.New("clipboard: empty drop list")
	}
	var total int
	for _, p := range paths {
		encoded := utf16.Encode([]rune(p))
		total += (len(encoded) + 1) * 2 // + null terminator per path
	}
	total += 2 // final double-null terminator

	buf := make([]byte, dropFilesHeaderSize+total)
	h := (*dropFiles)(unsafe.Pointer(&buf[0]))
	h.pFiles = dropFilesHeaderSize
	h.fWide = 1 // TRUE: the list is wide characters

	off := dropFilesHeaderSize
	for _, p := range paths {
		encoded := utf16.Encode([]rune(p))
		for _, u := range encoded {
			binaryPutUint16(buf, off, u)
			off += 2
		}
		binaryPutUint16(buf, off, 0)
		off += 2
	}
	binaryPutUint16(buf, off, 0) // list terminator (second null)
	return buf, nil
}

// rawPtr materializes a GlobalLock address (opaque kernel pointer returned by a syscall) as
// unsafe.Pointer for a bounded memcpy; the indirection through the local is the standard
// vet-clean pattern for syscall-returned memory.
func rawPtr(u uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&u))
}

// binaryPutUint16 writes little-endian without importing encoding/binary for one operation.
func binaryPutUint16(b []byte, off int, v uint16) {
	b[off] = byte(v)
	b[off+1] = byte(v >> 8)
}

func lastErr(e1 error) error {
	if e1 != nil && e1 != windows.ERROR_SUCCESS {
		return e1
	}
	return errors.New("operation failed (GetLastError: clipboard may be owned by another window)")
}
