package main

import (
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/apkgap/gconverter/internal/domain"
)

// exitRecorder captures the Debug.FirstErrorCode state across the frozen domain.Logger surface
// (the interface exposes no getter). domain.Logger.ErrorCode is the single place legacy coded
// errors enter, so the wrapper is complete and thread-safe.
type exitRecorder struct {
	mu   sync.Mutex
	code int
}

func (r *exitRecorder) Record(code int) {
	if code == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.code == 0 {
		r.code = code
	}
}

func (r *exitRecorder) Code() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.code
}

// emittingLogger decorates the Worker A diagnostics logger with (a) the exit-code recording
// above and (b) a forwarding hook for the diagnostics:entry Wails event (§ 5.3: throttling and
// batching live in app.diagnosticPump; this decorator only enqueues). The wrapped logger's
// unbounded per-thread FILE sink stays untouched — parity with docs/03 § 4.5.
type emittingLogger struct {
	inner    domain.Logger
	recorder *exitRecorder
	sink     func(domain.DiagnosticsEvent)
	thread   string
	dropped  atomic.Uint64
}

func newEmittingLogger(inner domain.Logger, rec *exitRecorder,
	sink func(domain.DiagnosticsEvent)) domain.Logger {
	return &emittingLogger{inner: inner, recorder: rec, sink: sink}
}

func (l *emittingLogger) forward(level, thread, text string, code int) {
	if l.sink == nil {
		return
	}
	l.sink(domain.DiagnosticsEvent{Thread: thread, Level: level, Text: text, Code: code})
}

func (l *emittingLogger) Log(format string, args ...any) {
	l.inner.Log(format, args...)
	l.forward("log", l.currentThread(), fmt.Sprintf(format, args...), 0)
}

func (l *emittingLogger) LogThread(threadName string, format string, args ...any) {
	l.inner.LogThread(threadName, format, args...)
	l.forward("log", threadName, fmt.Sprintf(format, args...), 0)
}

func (l *emittingLogger) Error(message string) {
	l.inner.Error(message)
	l.forward("error", l.currentThread(), message, 0)
}

func (l *emittingLogger) ErrorCode(code int, message string) {
	// Text rendering ("... (code 0x%X)") happens inside Worker A's logger; the event carries the
	// structured code, matching DiagnosticsEvent.Code omitempty semantics.
	l.inner.ErrorCode(code, message)
	l.recorder.Record(code)
	l.forward("error", l.currentThread(), message, code)
}

func (l *emittingLogger) Flush()      { l.inner.Flush() }
func (l *emittingLogger) Dir() string { return l.inner.Dir() }
func (l *emittingLogger) currentThread() string {
	if l.thread != "" {
		return l.thread
	}
	return "Application"
}
