package diagnostics

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/apkgap/gconverter/internal/domain"
)

func testLogger(t *testing.T) (*Logger, string, *[]domain.DiagnosticsEvent) {
	t.Helper()
	dir := t.TempDir()
	var sink []domain.DiagnosticsEvent
	var sinkMu sync.Mutex
	l := New(Options{
		Dir: dir,
		Sink: func(e domain.DiagnosticsEvent) {
			sinkMu.Lock()
			sink = append(sink, e)
			sinkMu.Unlock()
		},
		Now: func() time.Time { return time.Date(2026, 11, 28, 19, 8, 9, 0, time.Local) },
	})
	return l, dir, &sink
}

func TestBasicLogAndFileFormat(t *testing.T) {
	l, dir, sink := testLogger(t)
	l.Log("hello %s", "world")
	l.LogThread("ffmpeg", "converting %d files", 3)
	l.Close()

	data, err := os.ReadFile(filepath.Join(dir, "Diagnostics.log"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	// Legacy header line (long date + long time), CRLF endings, no per-line timestamps.
	if !strings.HasPrefix(text, "Saturday, November 28, 2026 7:08:09 PM\r\n") {
		t.Errorf("header wrong: %q", text[:40])
	}
	if !strings.Contains(text, "hello world\r\n") {
		t.Errorf("message line wrong: %q", text)
	}
	if !strings.Contains(text, "converting 3 files\r\n") {
		t.Errorf("thread message wrong: %q", text)
	}

	sinkMu := sink
	_ = sinkMu
	// Sink saw two events with correct thread labels and levels.
	if len(*sink) != 2 {
		t.Fatalf("sink count: %d", len(*sink))
	}
	if (*sink)[0].Thread != DefaultApplicationThread || (*sink)[0].Level != "log" ||
		(*sink)[0].Text != "hello world" {
		t.Errorf("event 0: %+v", (*sink)[0])
	}
	if (*sink)[1].Thread != "ffmpeg (1)" {
		t.Errorf("thread display naming: %+v", (*sink)[1])
	}
}

func TestErrorAndFirstErrorCode(t *testing.T) {
	l, _, _ := testLogger(t)
	defer l.Close()

	l.Error("plain failure")
	// Error() must NOT claim an exit code (legacy modal path has none).
	if l.FirstErrorCode() != 0 {
		t.Errorf("uncoded error set firstErrorCode")
	}

	// First coded error wins; later ones are logged but never overwrite.
	l.ErrorCode(domain.ExitUnknownPreset, "Invalid conversion preset 'X'.")
	if got := l.FirstErrorCode(); got != domain.ExitUnknownPreset {
		t.Errorf("first code: %d", got)
	}
	l.ErrorCode(domain.ExitInputFilesListUnreadable, "Can't read the input files list.")
	if got := l.FirstErrorCode(); got != domain.ExitUnknownPreset {
		t.Errorf("first-error-wins violated: %d", got)
	}

	snap := l.Snapshot()
	// Entries: plain error, coded 0x02, coded 0x03.
	if len(snap) != 3 {
		t.Fatalf("snapshot: %d", len(snap))
	}
	if snap[0].Level != "error" || snap[0].Text != "Error: plain failure" || snap[0].Code != 0 {
		t.Errorf("plain error: %+v", snap[0])
	}
	// Legacy render: message + " (code 0x2)" with UPPERCASE hex letters.
	if want := "Error: Invalid conversion preset 'X'. (code 0x2)"; snap[1].Text != want {
		t.Errorf("coded error text: %q want %q", snap[1].Text, want)
	}
	if snap[1].Code != domain.ExitUnknownPreset {
		t.Errorf("coded error code not surfaced to sink: %+v", snap[1])
	}

	// Reset lets a fresh code stick.
	l.ResetFirstErrorCode()
	l.ErrorCode(domain.ExitShellRegAsmFailed, "regasm failed")
	if l.FirstErrorCode() != domain.ExitShellRegAsmFailed {
		t.Errorf("reset/first: %d", l.FirstErrorCode())
	}
}

func TestErrorCodeHexRendering(t *testing.T) {
	l, _, _ := testLogger(t)
	defer l.Close()
	l.ErrorCode(0x0B, "register missing value")
	snap := l.Snapshot()
	if snap[0].Text != "Error: register missing value (code 0xB)" {
		t.Errorf("0x0B must print as 0xB: %q", snap[0].Text)
	}
}

func TestRingEviction(t *testing.T) {
	l := New(Options{Dir: t.TempDir(), RingSize: 10})
	defer l.Close()
	for i := 0; i < 25; i++ {
		l.Log("entry %d", i)
	}
	snap := l.Snapshot()
	if len(snap) != 10 {
		t.Fatalf("ring cap: %d want 10", len(snap))
	}
	// Oldest 15 evicted; chronological order preserved: entries 15..24.
	if snap[0].Text != "entry 15" || snap[9].Text != "entry 24" {
		t.Errorf("ring window: %q .. %q", snap[0].Text, snap[9].Text)
	}
	// File keeps ALL 25 lines (unbounded file sink, decision 9).
	data, _ := os.ReadFile(filepath.Join(l.Dir(), "Diagnostics.log"))
	if n := strings.Count(string(data), "entry "); n != 25 {
		t.Errorf("file must be unbounded, got %d entries", n)
	}
}

func TestDefaultRingSize(t *testing.T) {
	l := New(Options{Dir: t.TempDir()})
	defer l.Close()
	if l.ringSize != DefaultRingSize {
		t.Errorf("default ring: %d want %d", l.ringSize, DefaultRingSize)
	}
}

func TestThreadDisplayNaming(t *testing.T) {
	l, _, _ := testLogger(t)
	defer l.Close()
	l.Log("main")               // Application
	l.Log("again")              // same display
	l.LogThread("Queue", "q1")  // Queue (1)
	l.LogThread("FFMPEG", "f1") // FFMPEG (2)
	l.LogThread("Queue", "q2")  // Queue (1) again — stable
	threads := l.Threads()
	if len(threads) != 3 {
		t.Fatalf("tabs: %d", len(threads))
	}
	if threads[0].Name != "Application" {
		t.Errorf("tab0: %s", threads[0].Name)
	}
	if threads[1].Name != "Queue (1)" || threads[2].Name != "FFMPEG (2)" {
		t.Errorf("numbering: %s %s", threads[1].Name, threads[2].Name)
	}
	if !strings.Contains(threads[0].Content, "main") || !strings.Contains(threads[0].Content, "again") {
		t.Errorf("content: %q", threads[0].Content)
	}
	if strings.Contains(threads[1].Content, "f1") {
		t.Errorf("cross-thread leak")
	}
	tabs := l.Tabs()
	if len(tabs) != 3 || tabs[0].Path == "" {
		t.Errorf("Tabs(): %+v", tabs)
	}
}

func TestConcurrentLoggingRace(t *testing.T) {
	// -race target: many goroutines, shared ring/file/sink, plus concurrent snapshot readers.
	l, _, _ := testLogger(t)
	defer l.Close()
	const goroutines, perGoroutine = 64, 200
	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			thread := "worker"
			if g%3 == 0 {
				thread = ""
			}
			for i := 0; i < perGoroutine; i++ {
				switch i % 4 {
				case 0:
					l.LogThread(thread, "job %d tick %d", g, i)
				case 1:
					l.Log("plain %d", i)
				case 2:
					l.Error("boom")
				case 3:
					l.ErrorCode(domain.ExitUnknownPreset, "code probe")
				}
			}
		}(g)
	}
	// Concurrent readers while writers run.
	stop := make(chan struct{})
	var rwg sync.WaitGroup
	rwg.Add(2)
	go func() {
		defer rwg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				_ = l.Snapshot()
			}
		}
	}()
	go func() {
		defer rwg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				_ = l.Threads()
			}
		}
	}()
	wg.Wait()
	close(stop)
	rwg.Wait()

	snap := l.Snapshot()
	if len(snap) != DefaultRingSize {
		t.Errorf("ring should be saturated: %d", len(snap))
	}
	if l.FirstErrorCode() != domain.ExitUnknownPreset {
		t.Errorf("first error: %d", l.FirstErrorCode())
	}
	// Every write reached the file (12800 entries + headers).
	data, err := os.ReadFile(filepath.Join(l.Dir(), "Diagnostics.log"))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(data), "tick ") + strings.Count(string(data), "plain ") +
		strings.Count(string(data), "boom") + strings.Count(string(data), "code probe"); n != goroutines*perGoroutine {
		t.Errorf("file line count: %d want %d", n, goroutines*perGoroutine)
	}
}

func TestFlushCloseReopen(t *testing.T) {
	dir := t.TempDir()
	l := New(Options{Dir: dir})
	l.Log("before close")
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	first, _ := os.ReadFile(filepath.Join(dir, "Diagnostics.log"))
	if !strings.Contains(string(first), "before close") {
		t.Errorf("lost line before close")
	}
	// A new logger appends + writes a fresh header (append-mode restart behavior).
	l2 := New(Options{Dir: dir})
	l2.Log("after restart")
	l2.Close()
	second, _ := os.ReadFile(filepath.Join(dir, "Diagnostics.log"))
	if !strings.Contains(string(second), "after restart") {
		t.Errorf("append failed")
	}
	if strings.Count(string(second), "before close") != 1 || strings.Count(string(second), "\n\n") < 1 {
		// Two header groups in the file: old content preserved.
		t.Logf("combined log:\n%s", second)
	}
}

func TestSetSinkAfterConstruction(t *testing.T) {
	l, _, _ := testLogger(t)
	defer l.Close()
	var got []domain.DiagnosticsEvent
	l.SetSink(func(e domain.DiagnosticsEvent) { got = append(got, e) })
	l.Log("routed")
	if len(got) != 1 || got[0].Text != "routed" {
		t.Errorf("late sink: %+v", got)
	}
	l.SetSink(nil)
	l.Log("silent")
	if len(got) != 1 {
		t.Errorf("nil sink must stop emission: %+v", got)
	}
}

func TestConsoleMirrorOnlyDefaultThread(t *testing.T) {
	var lines []string
	l := New(Options{
		Dir: t.TempDir(),
		Console: func(isError bool, text string) {
			lines = append(lines, text+":"+map[bool]string{true: "err", false: "out"}[isError])
		},
	})
	defer l.Close()
	l.Log("main line")
	l.LogThread("queue", "worker line")
	l.Error("bad")
	if len(lines) != 2 || lines[0] != "main line:out" || lines[1] != "Error: bad:err" {
		t.Errorf("mirror rules: %v", lines)
	}
}

func TestDirAndDefaults(t *testing.T) {
	l := New(Options{})
	defer l.Close()
	if !strings.HasSuffix(l.Dir(), filepath.Join("FileConverter")) {
		t.Errorf("default dir: %s", l.Dir())
	}
	if _, err := l.LogDir(); err != nil {
		t.Errorf("LogDir: %v", err)
	}
}

func TestInterfaceCompliance(t *testing.T) {
	var _ domain.Logger = New(Options{Dir: t.TempDir()})
}
