// Package mwmanager implements the GConverter release plan for external media middlewares
// (docs/MIDDLEWARE_PLAN.md): ffmpeg ships bundled with the app, Ghostscript is fetched on demand,
// and an explicit user-confirmed "install ffmpeg" path exists for users who prefer the same
// on-demand flow.
//
// Design rules (hard, from the plan and AGENTS.md):
//
//   - NO parallel truth: every found/missing decision reuses converter.Resolve
//     (docs/00 § 7.6 exe-dir → bounded legacy walk-up → env → managed dir → gs-only PATH).
//   - HTTPS only, pinned hosts, a 400 MB size cap, no resume, optional SHA-256 pinning, partial
//     downloads and extractions are deleted on any failure, and nothing is ever executed elevated
//     or without an explicit user confirmation (confirm == true).
//   - The downloader and extractor are stdlib-only (net/http, crypto/sha256, archive/zip) so the
//     CGO_ENABLED=0 production invariant holds.
//   - Progress is reported through an injected callback with the same shape as the docs/00 § 5.3
//     diagnostics sink pattern; the Wails event glue lives in app_middleware.go and republishes
//     every Status change as a "middleware:status" event.
package mwmanager
