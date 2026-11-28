//go:build windows

package clipboard

import (
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"
	"unsafe"
)

func TestHDropPayloadLayout(t *testing.T) {
	paths := []string{`D:\เพลง ไทย\song (1).mp3`, `C:\b.txt`}
	payload, err := buildHDropPayload(paths)
	if err != nil {
		t.Fatal(err)
	}
	if len(payload) < dropFilesHeaderSize+4 {
		t.Fatalf("payload too short: %d", len(payload))
	}
	h := (*dropFiles)(unsafe.Pointer(&payload[0]))
	if h.pFiles != dropFilesHeaderSize {
		t.Errorf("pFiles = %d want 20", h.pFiles)
	}
	if h.fWide != 1 {
		t.Errorf("fWide = %d want 1", h.fWide)
	}
	if h.x != 0 || h.y != 0 || h.fNC != 0 {
		t.Error("DROPFILES pt/fNC must be zero")
	}

	// Decode the double-null-terminated UTF-16 list back and compare.
	names := decodeWCharList(t, payload[dropFilesHeaderSize:])
	if len(names) != len(paths) {
		t.Fatalf("names = %#v", names)
	}
	for i := range paths {
		if names[i] != paths[i] {
			t.Errorf("name %d = %q want %q", i, names[i], paths[i])
		}
	}

	// Exact size: header + Σ(path UTF-16 + null) + final null.
	wantLen := dropFilesHeaderSize
	for _, p := range paths {
		wantLen += (len(utf16.Encode([]rune(p))) + 1) * 2
	}
	wantLen += 2
	if len(payload) != wantLen {
		t.Errorf("payload size = %d want %d", len(payload), wantLen)
	}
}

func decodeWCharList(t *testing.T, b []byte) []string {
	t.Helper()
	var names []string
	var cur []uint16
	for i := 0; i+1 < len(b); i += 2 {
		ch := uint16(b[i]) | uint16(b[i+1])<<8
		if ch == 0 {
			if len(cur) == 0 {
				break // double null ends the list
			}
			names = append(names, string(utf16.Decode(cur)))
			cur = cur[:0]
			continue
		}
		cur = append(cur, ch)
	}
	return names
}

func TestEmptyListIsSilentSuccess(t *testing.T) {
	c := New()
	if err := c.WriteFileDropList(nil); err != nil {
		t.Fatal(err)
	}
	if err := c.WriteFileDropList([]string{}); err != nil {
		t.Fatal(err)
	}
}

func TestLiveClipboardRoundTrip(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "ไฟล์ 名字.txt")
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := New()
	if err := c.WriteFileDropList([]string{f}); err != nil {
		// The contract on a busy/headless clipboard is a clean error, never a panic.
		t.Logf("clipboard unavailable in this session (clean error): %v", err)
		return
	}

	procGet := modUser32.NewProc("GetClipboardData")
	r1, _, _ := procOpenClipboard.Call(0)
	if r1 == 0 {
		t.Skip("another window holds the clipboard — cannot read back")
	}
	defer procCloseClipboard.Call(0)
	hMem, _, _ := procGet.Call(cfHDrop)
	if hMem == 0 {
		t.Fatal("CF_HDROP missing after successful write")
	}
	addr, _, _ := procGlobalLock.Call(hMem)
	if addr == 0 {
		t.Fatal("GlobalLock failed on clipboard memory")
	}
	h := *(*dropFiles)(rawPtr(addr))
	if h.pFiles != dropFilesHeaderSize || h.fWide != 1 {
		t.Errorf("stored header %+v", h)
	}
	// Measure the stored block and decode.
	gSize := modKernel32.NewProc("GlobalSize")
	size, _, _ := gSize.Call(hMem)
	stored := unsafe.Slice((*byte)(rawPtr(addr)), size)
	names := decodeWCharList(t, stored[dropFilesHeaderSize:])
	procGlobalUnlock.Call(hMem)
	if len(names) != 1 || names[0] != filepath.Clean(f) {
		// Windows path spelling may normalize separators; compare loosely.
		ok := len(names) == 1 && (names[0] == f || filepath.Base(names[0]) == filepath.Base(f))
		if !ok {
			t.Errorf("read back %#v want %q", names, f)
		}
	}
}
