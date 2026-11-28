package diagnostics

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/apkgap/gconverter/internal/domain"
)

// DefaultRingSize is the in-memory entry cap (docs/00 § 13, "ring size documented choice"). It
// matches the 5,000-row virtualized render budget and comfortably holds a 500-file batch with a
// handful of lines per job. The FILE sink is unbounded; only the in-memory view rotates.
const DefaultRingSize = 5000

// DefaultApplicationThread is the legacy Debug.cs:136 first buffer name.
const DefaultApplicationThread = "Application"

// Options configures a Logger.
type Options struct {
	// Dir is the diagnostics directory; empty means %LOCALAPPDATA%\FileConverter (created on
	// demand). Diagnostics.log lives directly inside it.
	Dir string
	// RingSize overrides DefaultRingSize (<= 0 keeps the default).
	RingSize int
	// Sink receives every entry as a domain.DiagnosticsEvent for the "diagnostics:entry"
	// Wails event (Worker C wires it; throttling/batching is Worker C's). Called OUTSIDE the
	// logger lock.
	Sink func(domain.DiagnosticsEvent)
	// Console mirrors the legacy main-thread Console.WriteLine/ErrorLine: called with
	// (isError, text) for entries logged on the default "Application" thread. nil disables.
	Console func(isError bool, text string)
	// Now overrides the clock (tests). nil means time.Now.
	Now func() time.Time
}

// Logger is the thread-safe, ring-backed domain.Logger implementation.
type Logger struct {
	mu sync.Mutex

	dir        string
	ringSize   int
	ring       []domain.DiagnosticsEvent
	ringPos    int
	ringFull   bool
	sink       func(domain.DiagnosticsEvent)
	console    func(bool, string)
	now        func() time.Time
	file       *fileSink
	firstError int
	threadSeq  int
	threadName map[string]string // logical thread id → display name
}

var _ domain.Logger = (*Logger)(nil)

// New constructs a Logger. A missing/empty Options.Dir falls back to the FileConverter user-data
// folder, creating it lazily on first write (legacy FileConverterExtension.PathHelpers creates it
// eagerly; this port avoids surprising the file system until something is actually logged).
func New(opts Options) *Logger {
	dir := opts.Dir
	if dir == "" {
		dir = defaultDir()
	}
	size := opts.RingSize
	if size <= 0 {
		size = DefaultRingSize
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &Logger{
		dir:        dir,
		ringSize:   size,
		ring:       make([]domain.DiagnosticsEvent, 0, min(size, 1024)),
		sink:       opts.Sink,
		console:    opts.Console,
		now:        now,
		file:       newFileSink(dir),
		threadName: map[string]string{},
	}
}

func defaultDir() string {
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		if home, err := os.UserHomeDir(); err == nil {
			local = filepath.Join(home, "AppData", "Local")
		}
	}
	if local == "" {
		local = os.TempDir()
	}
	return filepath.Join(local, "FileConverter")
}

// Log records a message on the default ("Application") thread buffer — domain.Logger.Log.
// Legacy Debug.Log ran on Thread.CurrentThread; in the Go port anything without an explicit
// thread label belongs to the application thread (main goroutine in the legacy sense).
func (l *Logger) Log(format string, args ...interface{}) {
	l.record("", false, 0, sprintf(format, args...))
}

// LogThread records a message under an explicit thread label (domain.Logger.LogThread),
// reproducing the legacy per-thread DiagnosticsData tabs, e.g. "ConversionQueueThread" →
// display "ConversionQueueThread (1)" (Debug.cs:134-141, docs/03 § 4.5).
func (l *Logger) LogThread(threadName string, format string, args ...interface{}) {
	l.record(threadName, false, 0, sprintf(format, args...))
}

// Error is the domain.Logger face of the legacy no-code modal path Debug.LogError(message)
// (Debug.cs:80-85): the Go port logs "Error: {message}" (the WPF MessageBox is replaced by the
// frontend dialog Worker C raises from the diagnostics:entry event).
func (l *Logger) Error(message string) {
	l.record("", true, 0, "Error: "+message)
}

// ErrorCode mirrors Debug.LogError(errorCode, message) (Debug.cs:87-95): it stores the FIRST
// non-zero code in FirstErrorCode, then logs "Error: {message} (code 0x{CODE})" with the exact
// legacy render of domain.ErrorText. Later coded errors still log, but never overwrite
// firstError — first-error-wins is what main.go returns from os.Exit.
func (l *Logger) ErrorCode(code int, message string) {
	l.mu.Lock()
	if l.firstError == 0 {
		l.firstError = code
	}
	l.mu.Unlock()
	l.record("", true, code, "Error: "+domain.ErrorText(message, code))
}

// FirstErrorCode is the Debug.FirstErrorCode equivalent (exit code for the process). Zero means
// no coded error was recorded.
func (l *Logger) FirstErrorCode() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.firstError
}

// ResetFirstErrorCode clears the sticky code (used by tests and by a re-run inside one process —
// the legacy singleton never needed this because each run was a fresh process).
func (l *Logger) ResetFirstErrorCode() {
	l.mu.Lock()
	l.firstError = 0
	l.mu.Unlock()
}

// Dir reports the diagnostics directory (domain.Logger.Dir).
func (l *Logger) Dir() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.dir
}

// LogDir creates (if needed) and returns the diagnostics directory (Debug.cs:44 eager-create).
// It is separate from Dir() so Dir() stays a pure getter.
func (l *Logger) LogDir() (string, error) {
	l.mu.Lock()
	dir := l.dir
	l.mu.Unlock()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return dir, err
	}
	return dir, nil
}

// Flush pushes buffered file writes to disk (Debug.Release / app exit).
func (l *Logger) Flush() {
	l.mu.Lock()
	file := l.file
	l.mu.Unlock()
	if file != nil {
		file.flush()
	}
}

// Close flushes and releases the file handle (Debug.Release). The ring and metadata are kept for
// a final Snapshot read.
func (l *Logger) Close() error {
	l.Flush()
	l.mu.Lock()
	file := l.file
	l.mu.Unlock()
	if file != nil {
		return file.close()
	}
	return nil
}

// SetSink installs/updates the diagnostics:entry emitter after construction (Worker C wiring in
// app.startup). Passing nil disables emission. The sink is invoked outside the logger lock so it
// may call back into the logger safely.
func (l *Logger) SetSink(fn func(domain.DiagnosticsEvent)) {
	l.mu.Lock()
	l.sink = fn
	l.mu.Unlock()
}

// SetConsole installs/updates the main-thread console mirror (Debug.cs:116-130).
func (l *Logger) SetConsole(fn func(isError bool, text string)) {
	l.mu.Lock()
	l.console = fn
	l.mu.Unlock()
}

// Snapshot returns a copy of the current ring contents in chronological order (oldest first).
// The UI virtualizer and Worker C's GetDiagnosticsLogs read through this.
func (l *Logger) Snapshot() []domain.DiagnosticsEvent {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]domain.DiagnosticsEvent, 0, len(l.ring))
	if l.ringFull {
		out = append(out, l.ring[l.ringPos:]...)
		out = append(out, l.ring[:l.ringPos]...)
		return out
	}
	return append(out, l.ring...)
}

// Threads returns the legacy per-thread tab grouping: display name → its entries in order,
// plus the shared file path. Worker C maps this to []domain.DiagnosticsTabDTO (docs/03 § 4.5).
func (l *Logger) Threads() []ThreadTab {
	l.mu.Lock()
	defer l.mu.Unlock()

	// Preserve first-seen order of thread display names.
	var order []string
	byThread := map[string][]domain.DiagnosticsEvent{}
	for _, e := range l.orderedRingLocked() {
		if _, ok := byThread[e.Thread]; !ok {
			order = append(order, e.Thread)
		}
		byThread[e.Thread] = append(byThread[e.Thread], e)
	}
	out := make([]ThreadTab, 0, len(order))
	for _, name := range order {
		var b strings.Builder
		for _, e := range byThread[name] {
			b.WriteString(e.Text)
			b.WriteByte('\n')
		}
		out = append(out, ThreadTab{Name: name, Content: b.String(), Path: l.file.logPath()})
	}
	return out
}

// ThreadTab is the internal grouping behind domain.DiagnosticsTabDTO.
type ThreadTab struct {
	Name    string
	Content string
	Path    string
}

func (l *Logger) record(threadID string, isError bool, code int, text string) {
	display := l.threadDisplay(threadID)
	event := domain.DiagnosticsEvent{Thread: display, Level: levelOf(isError), Text: text, Code: code}

	l.mu.Lock()
	l.pushRingLocked(event)
	sink := l.sink
	console := l.console
	isMain := threadID == "" || threadID == DefaultApplicationThread
	file := l.file
	l.mu.Unlock()

	// File sink is unthrottled and never lost (docs/00 § 13).
	if file != nil {
		file.write(l.stamp(), text)
	}
	// Legacy console mirror: main thread only, error → ErrorLine, else WriteLine (Debug.cs:116-130).
	if console != nil && isMain {
		console(isError, text)
	}
	if sink != nil {
		sink(event)
	}
}

func (l *Logger) stamp() time.Time {
	return l.now()
}

// threadDisplay maps a logical thread id to the legacy "{Name} ({n})" / "Application" naming,
// assigning sequence numbers in first-seen order (Debug.cs:134-141, docs/03 § 4.5). The default
// thread is always "Application"; any other first-seen id becomes "{id} (1)", and a repeat of the
// same id keeps its already-assigned display name.
func (l *Logger) threadDisplay(threadID string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if threadID == "" || threadID == DefaultApplicationThread {
		if name, ok := l.threadName[DefaultApplicationThread]; ok {
			return name
		}
		l.threadName[DefaultApplicationThread] = DefaultApplicationThread
		return DefaultApplicationThread
	}
	if name, ok := l.threadName[threadID]; ok {
		return name
	}
	// Legacy numbers the non-default threads with a running count; the display uses the raw id
	// suffixed by its first-seen index (starting at 1), e.g. "ffmpeg (1)".
	l.threadSeq++
	name := fmt.Sprintf("%s (%d)", threadID, l.threadSeq)
	l.threadName[threadID] = name
	return name
}

func (l *Logger) pushRingLocked(e domain.DiagnosticsEvent) {
	if len(l.ring) < l.ringSize {
		l.ring = append(l.ring, e)
		if len(l.ring) == l.ringSize {
			l.ringFull = true
			l.ringPos = 0
		}
		return
	}
	l.ring[l.ringPos] = e
	l.ringPos = (l.ringPos + 1) % l.ringSize
}

func (l *Logger) orderedRingLocked() []domain.DiagnosticsEvent {
	if !l.ringFull {
		return l.ring
	}
	out := make([]domain.DiagnosticsEvent, 0, l.ringSize)
	out = append(out, l.ring[l.ringPos:]...)
	out = append(out, l.ring[:l.ringPos]...)
	return out
}

func levelOf(isError bool) string {
	if isError {
		return "error"
	}
	return "log"
}

func sprintf(format string, args ...interface{}) string {
	if len(args) == 0 {
		return format
	}
	return fmt.Sprintf(format, args...)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
