// Package diagnostics implements domain.Logger — GConverter's logging core (GConverter: the Go port of File Converter 2.2.0).
//
// Legacy ground truth: Application/FileConverter/Diagnostics/Debug.cs (thread-keyed buffers,
// FirstErrorCode, main-thread console mirror, "Error: {message}" and "(code 0x{X})" renderings)
// and Diagnostics/DiagnosticsData.cs (per-thread file + Content rebuild). The storage layout in
// this port follows the Worker-A brief and docs/00 § 15: ONE append-only
// %LOCALAPPDATA%\FileConverter\Diagnostics.log instead of the legacy per-run
// Diagnostics-{H}h{M}m{S}s folder (docs/03 § 4.5), which makes the file trivially tail-able for
// CLI/shell-launcher invocations that die before a folder would be useful.
//
// Memory policy (documented deviation, BUILDLOG_A decision 9): the in-memory ring is capped at
// DefaultRingSize entries per worker-A brief, while the FILE sink is unbounded like the legacy
// unbounded List<string> — nothing is lost, only the UI-visible buffer rotates.
//
// This package must not import Wails: structured entries leave through an injectable sink
// (constructor option or SetSink), which Worker C forwards to the frozen "diagnostics:entry"
// event (docs/00 § 5.3). Throttling is Worker C's responsibility; the file sink is never
// throttled.
package diagnostics
