// app_middleware.go — the on-demand middleware surface (docs/MIDDLEWARE_PLAN.md). This file is
// the ONLY place the middleware workflow touches the App boundary: three NEW bound methods on
// top of the frozen 27 (docs/00 § 5.2) plus the "middleware:status" event glue (the eighth
// event, new with the release plan; § 5.3 stays otherwise untouched).
//
// app.go / app_bound.go are deliberately NOT edited (Worker C ownership): the manager is a
// lazily-built package singleton wired to converter.Resolve so status can never diverge from the
// § 7.6 resolution chain the converters themselves use, and every progress tick is pushed
// through the existing a.emit sink (docs/00 § 5.3 diagnostics pattern: Go-side callback →
// Wails event → React gateway).

package main

import (
	"sync"

	"github.com/apkgap/gconverter/internal/converter"
	"github.com/apkgap/gconverter/internal/mwmanager"
)

// middlewareBoundNames lists the three additions for the docs/00 § 5.2 registry (they are NOT
// part of the frozen 27; frontend/wailsjs + docs regeneration must include them verbatim).
var middlewareBoundNames = []string{"GetMiddlewareStatus", "InstallMiddleware", "CancelMiddlewareInstall"}

// EventMiddlewareStatus is the frozen event name of the release plan (lowercase, colon
// separated, § 5.3 style). Payload: one mwmanager.Status JSON object.
const EventMiddlewareStatus = mwmanager.EventStatusName

var (
	mwManagerOnce sync.Once
	mwManagerInst *mwmanager.Manager
)

// middlewareManager lazily constructs the process-wide manager. The resolver prefers the App's
// wired deps.Middleware (identical to converter.Resolve in main.go, but overridable in app
// tests); the emitter forwards every status through a.emit, which no-ops safely before startup.
func (a *App) middlewareManager() *mwmanager.Manager {
	mwManagerOnce.Do(func() {
		resolve := converter.Resolve
		if a.deps.Middleware != nil {
			resolve = a.deps.Middleware
		}
		mwManagerInst = mwmanager.New(mwmanager.Options{
			Resolve: resolve,
			Emit: func(st mwmanager.Status) {
				a.emit(EventMiddlewareStatus, st)
			},
		})
	})
	return mwManagerInst
}

// GetMiddlewareStatus snapshots both managed components: {ffmpeg, ghostscript} ×
// {found|missing|installing|error} with resolved path, § 7.6 source label, best-effort version
// and, while an install runs, the progress percent. Errors are impossible by construction (a
// failed resolution is a "missing" row, not a rejection), but the error return stays so the
// signature matches the reject-with-legacy-string rule if a future release adds fallible
// probes.
func (a *App) GetMiddlewareStatus() ([]mwmanager.Status, error) {
	return a.middlewareManager().Status(a.contextOrBackground()), nil
}

// InstallMiddleware starts the confirmed on-demand download+extract workflow for "ffmpeg" or
// "ghostscript" and returns as soon as the request is accepted; progress and the terminal state
// arrive on the middleware:status event. confirm MUST be true — unattended byte is forbidden
// (plan § Safety), so confirm=false rejects with a stable message the UI must surface first.
// The returned error style follows § 5.2: rejected promises carry the human-readable cause.
func (a *App) InstallMiddleware(name string, confirm bool) error {
	return a.middlewareManager().Install(a.contextOrBackground(), name, confirm)
}

// CancelMiddlewareInstall aborts an in-flight install (deleting every partial artifact). It
// reports whether a workflow was actually running — false means "nothing to cancel".
func (a *App) CancelMiddlewareInstall(name string) bool {
	return a.middlewareManager().Cancel(name)
}
