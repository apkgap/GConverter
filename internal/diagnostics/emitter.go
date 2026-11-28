package diagnostics

import (
	"github.com/apkgap/gconverter/internal/domain"
)

// emitter.go — the boundary helpers Worker C needs to wire this logger to the frozen
// "diagnostics:entry" event and the GetDiagnosticsLogs bound method (docs/00 § 5.2/§ 5.3).
// Nothing here imports Wails; app.go supplies the Sink and maps the returned DTOs.

// Tabs returns the per-thread log tables already shaped as domain.DiagnosticsTabDTO for
// App.GetDiagnosticsLogs: Name = legacy tab header ("Application", "ffmpeg (1)", …),
// Content = the thread's whole log text (rebuilt from the ring like DiagnosticsData.Content),
// Path = the shared Diagnostics.log path (the port keeps ONE append file; legacy had
// Diagnostics{id}.log per thread inside a per-run folder — docs/03 § 4.5, deviation recorded).
func (l *Logger) Tabs() []domain.DiagnosticsTabDTO {
	threads := l.Threads()
	out := make([]domain.DiagnosticsTabDTO, 0, len(threads))
	for _, t := range threads {
		out = append(out, domain.DiagnosticsTabDTO{Name: t.Name, Content: t.Content, Path: t.Path})
	}
	return out
}

// WailsSink is the exact signature Worker C passes into runtime.EventsEmit for
// domain.EventDiagnosticsEntry:
//
//	logger.SetSink(func(e domain.DiagnosticsEvent) {
//	    runtime.EventsEmit(ctx, domain.EventDiagnosticsEntry, e)
//	})
//
// Throttling (20 Hz / batched array above 50 entries/s, docs/00 § 5.3) lives on the Worker C
// side; this package guarantees the file sink is never throttled and the ring never blocks.
type WailsSink = func(domain.DiagnosticsEvent)

// compile-time check that the alias matches the Options field.
var _ func(domain.DiagnosticsEvent) = WailsSink(nil)
