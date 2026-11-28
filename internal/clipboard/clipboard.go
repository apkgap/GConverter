// Package clipboard implements domain.ClipboardAPI: the CF_HDROP drop-list writer that runs
// after a successful batch when Settings.CopyFilesInClipboardAfterConversion is enabled
// (ConversionService.cs:139-145 → Helpers.CopyFilesToClipboard, WinForms
// Clipboard.SetFileDropList, docs/01 §5.5 item 3, docs/03 §6.4).
//
// The Go port drives the raw Win32 clipboard API directly (no WinForms, no CGO):
//
//	OpenClipboard(hwnd=nil) → EmptyClipboard →
//	DROPFILES header {pFiles=20, fWide=true} + UTF-16 double-null-separated path list into
//	GMEM_MOVEABLE global memory registered as CF_HDROP → SetClipboardData → CloseClipboard.
//
// THREAD SAFETY / APARTMENT NOTE (docs/01 §5.5: the legacy worker ran on a dedicated STA
// thread): the clipboard is owned process-wide per OpenClipboard call, and global-memory
// ownership transfers to the clipboard on a successful SetClipboardData. Every exported call
// therefore runtime.LockOSThread()s its goroutine for the whole open→set→close sequence and
// serializes concurrent callers behind a package mutex. On non-Windows platforms the
// implementation is a documented no-op (drop_other.go).
package clipboard
