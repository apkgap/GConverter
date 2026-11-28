package diagnostics

import (
	"os"
	"path/filepath"
	"sync"
	"time"
)

// fileSink is the append-only Diagnostics.log writer (Worker-A brief layout; docs/00 § 15 names
// this file). Format follows the legacy DiagnosticsData.cs behavior reproduced faithfully:
//
//   - first write into a NEW (or restarted) run emits the header line
//     "<long date> <long time>" followed by a blank line, exactly like
//     DiagnosticsData.Initialize → Log($"{DateTime.Now.ToLongDateString()} {ToLongTimeString()}\n")
//     (DiagnosticsData.cs:60-67) — the port uses the invariant en-US shape of those two calls,
//     since .NET's versions are culture-dependent;
//   - every entry is then written as ONE RAW line, no per-line timestamp (docs/03 § 4.5:
//     "subsequent lines = the raw logged message without per-line timestamps"), CRLF like the
//     .NET StreamWriter default on Windows;
//   - each write is flushed (DiagnosticsData.Log calls Flush per line, lines 75-82);
//   - the file is append-mode: unlike the legacy per-run folder, restarts do NOT create a new
//     file; a fresh header separates runs.
//
// The sink has its own mutex: the Logger releases its lock before writing, so concurrent
// goroutines interleave here.
type fileSink struct {
	mu     sync.Mutex
	dir    string
	path   string
	file   *os.File
	closed bool
}

func newFileSink(dir string) *fileSink {
	return &fileSink{dir: dir, path: filepath.Join(dir, "Diagnostics.log")}
}

func (f *fileSink) write(ts time.Time, line string) {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return
	}
	if err := f.ensureLocked(ts); err != nil {
		// Never let diagnostics bring the app down (legacy had no tested IO-failure path); stop
		// trying after the directory itself is unusable.
		f.closed = true
		return
	}
	f.file.WriteString(replaceLineBreaks(line))
	f.file.WriteString("\r\n")
	// Per-line flush is legacy behavior and keeps the file useful after a crash.
	f.file.Sync()
}

func (f *fileSink) ensureLocked(ts time.Time) error {
	if f.file != nil {
		return nil
	}
	if err := os.MkdirAll(f.dir, 0o755); err != nil {
		return err
	}
	file, err := os.OpenFile(f.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	f.file = file
	// Header for every (re)opened run (legacy wrote one header per DiagnosticsData instance,
	// including on append to a pre-existing file).
	f.file.WriteString(headerLine(ts))
	f.file.WriteString("\r\n")
	return nil
}

// replaceLineBreaks normalizes embedded LF inside a message to CRLF so every logged entry stays
// one physical line group consistent with the file's line ending style.
func replaceLineBreaks(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' && (i == 0 || s[i-1] != '\r') {
			out = append(out, '\r', '\n')
			continue
		}
		out = append(out, s[i])
	}
	return string(out)
}

// headerLine renders the legacy ToLongDateString + " " + ToLongTimeString pair in its invariant
// en-US form, e.g. "Monday, November 28, 2026 7:08:09 PM".
func headerLine(ts time.Time) string {
	longDate := ts.Format("Monday, January 2, 2006")
	longTime := ts.Format("3:04:05 PM")
	return longDate + " " + longTime
}

func (f *fileSink) flush() {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.file != nil {
		f.file.Sync()
	}
}

func (f *fileSink) close() error {
	if f == nil {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	if f.file != nil {
		err := f.file.Close()
		f.file = nil
		return err
	}
	return nil
}

// logPath reports the log file location (used for ThreadTab.Path and GetAppInfo). A nil sink
// yields "".
func (f *fileSink) logPath() string {
	if f == nil {
		return ""
	}
	return f.path
}
