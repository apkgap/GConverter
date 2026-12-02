// Root Wails v2 host of GConverter — the Go port of File Converter 2.2.0 (Worker C). app.go owns
// the App struct, the
// lifecycle (startup matrix, shutdown, second-instance ingest), the event bridges (the 7 frozen
// events of docs/00 § 5.3) and the auto-exit coordinator (docs/03 § 2.7/§ 2.8 + § 6.5).
//
// The 27 bound methods of docs/00 § 5.2 live in app_bound.go; upgrade plumbing in app_upgrade.go;
// the diagnostics-forwarding logger decorator in logger_wrap.go. Concrete service construction
// (Worker A/B packages) lives ONLY in main.go — app.go depends exclusively on the frozen
// internal/domain interfaces plus Worker C's own ipc/shell packages and the Wails v2 runtime.
package main

import (
	"context"
	"embed"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/options"
	wailsrt "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/apkgap/gconverter/internal/domain"
	"github.com/apkgap/gconverter/internal/ipc"
	"github.com/apkgap/gconverter/internal/updater"
)

// AppDeps injects the frozen worker interfaces. Every field is consumed through internal/domain
// only, so this file compiles independently of Worker A/B concrete types (their constructors are
// referenced only in main.go).
type AppDeps struct {
	Store     domain.StoreAPI
	Template  domain.TemplateAPI
	Logger    domain.Logger
	Engine    domain.ServiceAPI
	Clipboard domain.ClipboardAPI
	Installer InstallerAPI
	// Middleware resolves bundled tools with the docs/00 § 7.6 order; main.go wires it to
	// converter.Resolve (frozen § 16 identifier).
	Middleware func(tool string) (path, source string, err error)
	// NoBatchPoll is set by main.go when the wired engine publishes jobs:batch-updated /
	// queue:summary itself through the Emitter interface (internal/engine does). The app then
	// skips its 80 ms ServiceAPI fallback poller so events are never doubled.
	NoBatchPoll bool
}

// InstallerAPI is the frozen domain.InstallerAPI plus the concrete extras app.go drives from
// Worker C's own internal/shell package. *shell.Installer satisfies it.
type InstallerAPI interface {
	domain.InstallerAPI
	RegisterContextMenu() error
	UnregisterContextMenu() error
	SyncFromPresets(presets []*domain.Preset) error
	IsRegistered() bool
}

// App is the struct bound to Wails: exported methods become frontend calls (docs/00 § 8),
// unexported helpers stay invisible.
type App struct {
	deps AppDeps

	defaultSettingsXML []byte
	localeFS           embed.FS
	catalogs           map[string]map[string]string // culture code -> key -> value
	enCatalog          map[string]string            // pre-resolved fallback

	mu       sync.RWMutex
	ctx      context.Context // set in startup; nil until then (nothing may emit before)
	settings *domain.Settings
	locale   string
	log      domain.Logger // emitting decorator around deps.Logger
	firstErr *exitRecorder

	coalescer *ipc.Coalescer
	forwarder *ipc.LocalForwarder

	// pendingIngest buffers forwarded/second-instance CLIOptions that arrive BEFORE startup()
	// creates the coalescer (burst storm racing GUI cold-start). Drained inside startup().
	pendingIngest []domain.CLIOptions

	cli ipc.ParseResult // primary-instance command line (set by main before wails.Run)

	// auto-exit coordinator state (docs/03 § 2.7/§ 2.8)
	autoExitCancel bool
	counting       bool
	countStop      chan struct{}
	sessionEnding  bool
	quitRequested  bool

	// jobs:batch-updated delta bookkeeping
	pollStop  chan struct{}
	lastSig   map[string]string
	lastTotal domain.QueueSummaryDTO
	seenDrain bool

	// diagnostics:entry pump (§ 5.3: throttled 20 Hz, batched array when flooded; the file sink
	// inside Worker A's logger stays unthrottled)
	diagCh      chan domain.DiagnosticsEvent
	diagStop    chan struct{}
	diagDropped uint64

	// upgrade service state (docs/03 § 4.6; defects A1–A3 deliberately NOT ported)
	upgrade *domain.UpgradeInfoDTO

	// self-update state (docs/UPDATE_FLOW.md) — lazily built by updaterService in
	// app_upgrade.go; tests may pre-set it to a fake-feed manager
	updater *updater.Manager

	// window/navigation bookkeeping (§ 4.1 idempotency + cascade close)
	shown      map[string]bool
	activePage string

	// sessionFolders remembers empty preset folders created this session. Empty folders are not
	// serializable in the XML v4 schema — parity with legacy, where they also did not survive a
	// save/reload (docs/03 § 4.3 stores folder nodes only through preset FullNames).
	sessionFolders map[string]bool
}

// NewApp wires the host. defaultSettingsXML + localeFS mirror the docs/00 § 8 embedding idiom;
// the frozen services arrive through AppDeps.
func NewApp(defaultSettingsXML []byte, localeFS embed.FS, deps AppDeps) *App {
	a := &App{
		deps:               deps,
		defaultSettingsXML: defaultSettingsXML,
		localeFS:           localeFS,
		catalogs:           map[string]map[string]string{},
		log:                deps.Logger,
		shown:              map[string]bool{},
		sessionFolders:     map[string]bool{},
		lastSig:            map[string]string{},
		diagCh:             make(chan domain.DiagnosticsEvent, 1024),
		diagStop:           make(chan struct{}),
	}
	if deps.Logger != nil {
		a.firstErr = &exitRecorder{}
		a.log = newEmittingLogger(deps.Logger, a.firstErr, a.pushDiagnostic)
	}
	a.loadCatalogs()
	return a
}

// SetCommandLine hands the already-parsed primary argv (main.go ran the headless fast-exit
// commands BEFORE wails.Run) to the GUI lifecycle.
func (a *App) SetCommandLine(res ipc.ParseResult) { a.cli = res }

// ClaimIngestionEndpoint starts the named-pipe server as EARLY as possible — before any
// WebView2/Wails initialisation — making the pipe the authoritative single-instance gate
// (Phase-3 defect D-6: under a 25-process burst, Wails' mutex+FindWindow fold races and several
// processes start full GUI instances that die on the shared WebView2 user-data lock, losing
// their batches). Returns:
//
//	ipc.ClaimWon     — this process owns the endpoint; continue into wails.Run.
//	ipc.ClaimBusy    — a live primary owns it; the caller forwards its own CLIOptions through
//	                 the pipe (ForwardOwnBatch) and exits before showing any window.
//	ipc.ClaimError   — transport unavailable (permissions, exotic OS): log and proceed as a
//	                 normal Wails-single-instance app (the fallback path of docs/03 § 6.1).
func (a *App) ClaimIngestionEndpoint() int {
	f := ipc.NewLocalForwarder()
	f.OnForwarded(a.handleIngestedOptions)
	err := f.Start()
	switch {
	case err == nil:
		a.mu.Lock()
		a.forwarder = f
		a.mu.Unlock()
		return ipc.ClaimWon
	case errors.Is(err, ipc.ErrPrimaryAlreadyRunning):
		_ = f.Close()
		return ipc.ClaimBusy
	default:
		if a.log != nil {
			a.log.Log("IPC pipe server unavailable: %v (continuing without control channel)", err)
		}
		_ = f.Close()
		return ipc.ClaimError
	}
}

// ForwardOwnBatch sends this process's parsed command line to the live primary through the
// named pipe (second-instance fold). True on success — the caller must then exit 0 without ever
// touching the queue or showing a window; the primary buffers the options until its coalescer
// exists (pendingIngest drain in startup()).
func (a *App) ForwardOwnBatch() bool {
	sender := ipc.NewLocalForwarder()
	defer sender.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := sender.Send(ctx, a.cli.Options); err != nil {
		if a.log != nil {
			a.log.Log("Forwarding own batch to primary failed: %v — starting own instance instead.", err)
		}
		return false
	}
	return true
}

// Log returns the app's logger (the diagnostics:entry + exit-code recording decorator around the
// raw Worker A logger). main.go hands THIS instance to the Worker A/B constructors so every log
// line in the process reaches diagnostics:entry and the FirstErrorCode chain.
func (a *App) Log() domain.Logger { return a.log }

// Wire completes AppDeps after construction (store/engine arrive once their concrete types exist
// in main.go). Zero fields keep their previous values; the Logger is immutable.
func (a *App) Wire(d AppDeps) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if d.Store != nil {
		a.deps.Store = d.Store
	}
	if d.Template != nil {
		a.deps.Template = d.Template
	}
	if d.Engine != nil {
		a.deps.Engine = d.Engine
	}
	if d.Clipboard != nil {
		a.deps.Clipboard = d.Clipboard
	}
	if d.Installer != nil {
		a.deps.Installer = d.Installer
	}
	if d.Middleware != nil {
		a.deps.Middleware = d.Middleware
	}
}

// FinalExitCode is the process exit code after wails.Run returns: the FIRST coded diagnostic
// error of the session, exactly like Debug.FirstErrorCode → Application.Shutdown(code)
// (docs/03 § 2.4).
func (a *App) FinalExitCode() int {
	if a.firstErr != nil {
		return a.firstErr.Code()
	}
	return domain.ExitOK
}

// ---------------------------------------------------------------------------
// catalogs / translation (embedded localeFS, never from disk — docs/00 § 8)
// ---------------------------------------------------------------------------

func (a *App) loadCatalogs() {
	entries, err := fs.ReadDir(a.localeFS, "assets/i18n")
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		code := strings.TrimSuffix(e.Name(), ".json")
		data, err := a.localeFS.ReadFile("assets/i18n/" + e.Name())
		if err != nil {
			continue
		}
		var m map[string]string
		if err := json.Unmarshal(data, &m); err != nil {
			continue
		}
		a.catalogs[code] = m
	}
	a.enCatalog = a.catalogs["en"]
}

// T resolves a catalog key in the active locale: active dictionary → en dictionary → the key
// itself (same fallback chain as the frontend loader, docs/00 § 9). Positional {0}/{1}
// placeholders are substituted like string.Format.
func (a *App) T(key string, args ...any) string {
	a.mu.RLock()
	locale := a.locale
	a.mu.RUnlock()
	raw, ok := a.catalogs[locale][key]
	if !ok {
		raw, ok = a.enCatalog[key]
	}
	if !ok {
		raw = key
	}
	for i, arg := range args {
		raw = strings.ReplaceAll(raw, fmt.Sprintf("{%d}", i), fmt.Sprint(arg))
	}
	return raw
}

// defaultCatalogNames extracts preset full names from the embedded default catalog — the shell
// verb fallback when on-disk settings are unreadable (mirrors the extension's own
// Settings.default.xml fallback, docs/03 § 1.4).
func (a *App) defaultCatalogNames() []string {
	var doc struct {
		XMLName xml.Name `xml:"Settings"`
		Presets []struct {
			XMLName  xml.Name `xml:"ConversionPreset"`
			FullName string   `xml:"Name,attr"`
		} `xml:"ConversionPreset"`
	}
	if err := xml.Unmarshal(a.defaultSettingsXML, &doc); err != nil {
		return nil
	}
	out := make([]string, 0, len(doc.Presets))
	for _, p := range doc.Presets {
		out = append(out, p.FullName)
	}
	return out
}

// ---------------------------------------------------------------------------
// lifecycle
// ---------------------------------------------------------------------------

// startup implements the legacy OnStartup sequence (docs/03 § 2.5) on the Wails side:
// settings load → event/coalescer wiring → window matrix → conversion intent → upgrade probe.
func (a *App) startup(ctx context.Context) {
	a.mu.Lock()
	a.ctx = ctx
	a.mu.Unlock()

	if a.log != nil {
		a.log.Log("GConverter v%s (64 bits)", ipc.VersionString())
		a.log.Log("Session started (GUI).")
	}
	ipc.SetClientAudit(func(sid string) {
		if a.log != nil {
			a.log.Log("IPC pipe client connected: %s", sid)
		}
	})
	go a.diagnosticPump()

	// Settings: legacy SettingsService ctor ran Load() before navigation.
	if err := a.reloadSettings(domain.CorruptAsk); err != nil && a.log != nil {
		a.log.Log("Settings load issue: %v", err)
	}

	// Stale input-list sweep (launches that died before ingestion).
	if removed := ipc.SweepInputLists(os.TempDir(), 24*time.Hour); len(removed) > 0 && a.log != nil {
		a.log.Log("Removed %d stale gconverter-input-list remnants.", len(removed))
	}

	// Coalescer + pipe forwarder (docs/00 § 6).
	a.coalescer = ipc.NewCoalescer(domain.CoalesceWindow, 0, a.enqueueCoalesced)

	// Drain any batches that arrived via OnSecondInstanceLaunch / pipe forward BEFORE the
	// coalescer existed (the startup race: a burst can land in the few ms between ctx being set
	// and this line). Without this, those files are silently lost.
	a.mu.Lock()
	pending := a.pendingIngest
	a.pendingIngest = nil
	coalescer := a.coalescer
	a.mu.Unlock()
	for _, opts := range pending {
		a.deliverIngested(coalescer, opts)
	}

	// Pipe server: main.go claims the endpoint BEFORE wails.Run (authoritative single-instance
	// gate, Phase-3 D-6); only when no claim was attempted do we lazily start one here.
	if a.forwarder == nil {
		a.forwarder = ipc.NewLocalForwarder()
		a.forwarder.OnForwarded(a.handleIngestedOptions)
		if err := a.forwarder.Start(); err != nil && a.log != nil {
			a.log.Log("IPC pipe server not started: %v (single-instance channel still active)", err)
		}
	}

	// Engine termination → jobs:completed (mapper) + auto-exit coordinator.
	if a.deps.Engine != nil {
		a.deps.Engine.OnTerminated(a.onJobsTerminated)
	}
	a.startBatchPump()

	// Window matrix + intent (docs/03 § 2.5 — the code's independent-flag order, help exclusive).
	a.applyStartupMatrix()

	// Startup upgrade probe: fire-and-forget, never blocks (§ 2.6 step 3).
	if s := a.currentSettings(); s != nil && s.CheckUpgradeAtStartup {
		go a.upgradeStartupRoutine()
	}

	// Self-update housekeeping (docs/UPDATE_FLOW.md § Startup): sweep renamed-old-exe remnants +
	// stale staging, then finish a deferred swap a previous locked session left behind (a
	// successful deferred swap relaunches the updated binary and exits this process).
	go a.upgradeMaintenance()
}

func (a *App) upgradeStartupRoutine() {
	info := a.checkForUpgradeOnce()
	if info == nil || !info.Available {
		return
	}
	if !a.isReady() {
		return
	}
	a.emit(domain.EventAppNavigate, domain.NavigateEvent{Window: domain.WindowUpgrade})
	a.ShowWindow(domain.WindowUpgrade)
}

// shutdown mirrors Application.OnExit (§ 2.4/§ 4.5): stop coordinators, flush the logger. The
// broken legacy upgrade relaunch chain is NOT reproduced (docs/00 § 13, docs/03 § 7 A1).
func (a *App) shutdown(_ context.Context) {
	a.mu.Lock()
	a.sessionEnding = true
	stopCount, stopPoll, stopDiag := a.countStop, a.pollStop, a.diagStop
	if stopCount != nil {
		select {
		case <-stopCount:
			stopCount = nil
		default:
		}
	}
	a.mu.Unlock()
	if stopCount != nil {
		close(stopCount)
	}
	if stopPoll != nil {
		select {
		case <-stopPoll:
		default:
			close(stopPoll)
		}
	}
	if stopDiag != nil {
		select {
		case <-stopDiag:
		default:
			close(stopDiag)
		}
	}
	if a.coalescer != nil {
		a.coalescer.Close()
	}
	if a.forwarder != nil {
		_ = a.forwarder.Close()
	}
	if a.log != nil {
		a.log.Flush()
	}
}

// OnSecondInstanceLaunch is the Wails v2 single-instance callback. Signature per docs/00 § 8.1:
// it receives options.SecondInstanceData (NOT []string) whose Args are the CHILD's full command
// line including argv[0] and whose WorkingDirectory is the child's cwd. The child never runs
// queue code: its argv is re-parsed HERE, temp lists are ingested and deleted HERE, and files
// enter the 150 ms coalescer (docs/00 § 6).
func (a *App) OnSecondInstanceLaunch(data options.SecondInstanceData) {
	res := ipc.IngestSecondInstance(data.Args, data.WorkingDirectory, a.logf())
	if a.log != nil && len(data.Args) > 1 {
		a.log.Log("Second instance forwarded %d arg(s).", len(data.Args)-1)
	}
	if res.IsHeadless() {
		// Headless commands arriving through the single-instance channel cannot print to a
		// console (the child already exited); execute their side effects inside the primary and
		// log coded errors — the primary window must NOT appear and the primary must NOT exit.
		deps := ipc.HeadlessDeps{
			Stdout:    io.Discard,
			Stderr:    io.Discard,
			Log:       a.logf(),
			Store:     a.deps.Store,
			Installer: a.deps.Installer,
		}
		if _, handled := ipc.RunHeadless(res, deps); handled {
			if res.Terminal == ipc.TerminalPostInstallInit &&
				a.reloadSettings(domain.CorruptDeleteAndRebuild) == nil {
				a.emit(domain.EventSettingsChanged, a.settingsPayload())
			}
			return
		}
	}
	a.handleIngestedOptions(res.Options)
	if res.Options.ConversionPresetName != "" || res.Options.ShowSettings ||
		res.Options.Verbose || len(res.Options.InputFiles) > 0 {
		a.raiseWindow()
	}
}

func (a *App) logf() ipc.Logf {
	if a.log == nil {
		return nil
	}
	return func(format string, args ...any) { a.log.Log(format, args...) }
}

// ---------------------------------------------------------------------------
// startup matrix (docs/03 § 2.5 table)
// ---------------------------------------------------------------------------

func (a *App) applyStartupMatrix() {
	r := a.cli
	if r.Options.ShowHelp {
		// help mode is exclusive: legacy Show(Pages.Help); return.
		a.ShowWindow(domain.WindowHelp)
		return
	}
	if r.HasConversionIntent() {
		settings := a.currentSettings()
		if settings == nil {
			if e := ipc.SettingsUnloadableError(a.userSettingsPath()); a.log != nil {
				a.log.ErrorCode(e.Code, e.Message)
			}
			a.requestQuit()
			return
		}
		if settings.ConversionPresetByName(r.Options.ConversionPresetName) == nil {
			if e := ipc.UnknownPresetError(r.Options.ConversionPresetName); a.log != nil {
				a.log.ErrorCode(e.Code, e.Message)
			}
			// legacy: needToRunConversionThread stays false, AskForShutdown → exit 0x02,
			// NO window shown.
			a.requestQuit()
			return
		}
		a.ShowWindow(domain.WindowMain)
		if len(r.Options.InputFiles) > 0 && a.coalescer != nil {
			a.coalescer.Add(r.Options.ConversionPresetName, r.Options.InputFiles)
		}
		if a.deps.Engine != nil {
			a.deps.Engine.Start(a.context())
		}
	}
	if r.Options.ShowSettings {
		a.ShowWindow(domain.WindowSettings)
	}
	if r.Options.Verbose {
		a.ShowWindow(domain.WindowDiagnostics)
	}
}

// ---------------------------------------------------------------------------
// ingestion / coalescing
// ---------------------------------------------------------------------------

// handleIngestedOptions is BOTH the pipe-forwarded sink and the second-instance argv sink.
// A burst that races GUI cold-start (coalescer not yet built) is buffered and delivered by the
// startup drain — files must never be lost between launcher spawn and window readiness.
func (a *App) handleIngestedOptions(opts domain.CLIOptions) {
	files := opts.InputFiles
	if opts.InputFilesListPath != "" && len(files) == 0 {
		if lines, err := ipc.ReadInputFileList(opts.InputFilesListPath); err == nil {
			files = lines
			ipc.DeleteIngestedInputList(opts.InputFilesListPath)
		} else if a.log != nil {
			a.log.ErrorCode(domain.ExitInputFilesListUnreadable,
				fmt.Sprintf("Can't read input files list: %v", err))
		}
	}
	opts.InputFiles = files

	a.mu.RLock()
	coalescer := a.coalescer
	a.mu.RUnlock()
	if coalescer == nil {
		a.mu.Lock()
		a.pendingIngest = append(a.pendingIngest, opts)
		a.mu.Unlock()
		if a.log != nil {
			a.log.Log("Ingest buffered pre-startup (preset=%q, %d file(s)); startup drain will enqueue.",
				opts.ConversionPresetName, len(files))
		}
		return
	}
	a.deliverIngested(coalescer, opts)
}

// deliverIngested performs the actual coalescer add + window raises for an ingested batch.
func (a *App) deliverIngested(coalescer *ipc.Coalescer, opts domain.CLIOptions) {
	if opts.ConversionPresetName != "" && len(opts.InputFiles) > 0 && coalescer != nil {
		a.ShowWindow(domain.WindowMain)
		a.raiseWindow()
		coalescer.Add(opts.ConversionPresetName, opts.InputFiles)
	}
	if opts.ShowSettings {
		a.ShowWindow(domain.WindowSettings)
		a.raiseWindow()
	}
	if opts.Verbose {
		a.ShowWindow(domain.WindowDiagnostics)
		a.raiseWindow()
	}
	if opts.ShowHelp && opts.ConversionPresetName == "" && !opts.ShowSettings && !opts.Verbose {
		a.ShowWindow(domain.WindowHelp)
		a.raiseWindow()
	}
}

// enqueueCoalesced turns one merged window batch into an engine enqueue. Invalid-preset and
// missing-settings outcomes reproduce the legacy coded errors (0x02/0x04) as LOGGED coded
// diagnostics here — unlike legacy AskForShutdown, the primary stays alive because other
// batches/windows own the session (documented deviation).
func (a *App) enqueueCoalesced(req domain.EnqueueBatchRequest) {
	if a.deps.Engine == nil {
		return
	}
	settings := a.currentSettings()
	if settings == nil {
		if e := ipc.SettingsUnloadableError(a.userSettingsPath()); a.log != nil {
			a.log.ErrorCode(e.Code, e.Message)
		}
		return
	}
	if settings.ConversionPresetByName(req.PresetName) == nil {
		if e := ipc.UnknownPresetError(req.PresetName); a.log != nil {
			a.log.ErrorCode(e.Code, e.Message)
		}
		a.emit(domain.EventQueueSummary, a.deps.Engine.Summary())
		return
	}
	ids, err := a.deps.Engine.EnqueueBatch(a.contextOrBackground(), req)
	if err != nil {
		if a.log != nil {
			a.log.Error(err.Error())
		}
		return
	}
	if len(ids) > 0 {
		a.ShowWindow(domain.WindowMain)
		a.deps.Engine.Start(a.contextOrBackground())
		a.raiseWindow()
	}
}

// raiseWindow = WindowShow + WindowUnminimise (docs/00 § 6 coalescer tail).
func (a *App) raiseWindow() {
	ctx := a.context()
	if ctx == nil {
		return
	}
	wailsrt.WindowShow(ctx)
	wailsrt.WindowUnminimise(ctx)
}

func (a *App) context() context.Context {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.ctx
}

func (a *App) isReady() bool { return a.context() != nil }

func (a *App) contextOrBackground() context.Context {
	if ctx := a.context(); ctx != nil {
		return ctx
	}
	return context.Background()
}

// ---------------------------------------------------------------------------
// event emission
// ---------------------------------------------------------------------------

func (a *App) emit(event string, payload any) {
	ctx := a.context()
	if ctx == nil {
		return
	}
	wailsrt.EventsEmit(ctx, event, payload)
}

// jobsCompletedPayload is the open-issue-#2 mapper: the frozen domain.ConversionJobsTerminated
// carries no JSON tags (Wails would emit AllConversionsSucceed) while § 5.3 freezes
// { allSucceed: boolean }. Mapping happens at THIS app boundary; internal/domain stays frozen.
type jobsCompletedPayload struct {
	AllSucceed bool `json:"allSucceed"`
}

// pushDiagnostic is the logger decorator's sink; overflow drops are acceptable because the
// per-thread FILES are the unthrottled truth (docs/03 § 4.5).
func (a *App) pushDiagnostic(ev domain.DiagnosticsEvent) {
	select {
	case a.diagCh <- ev:
	default:
		a.diagDropped++
	}
}

// diagnosticPump throttles diagnostics:entry to ≤ 20 Hz (§ 5.3) and switches to batched-array
// payloads while the rate exceeds 50 entries/s.
func (a *App) diagnosticPump() {
	const tick = 50 * time.Millisecond
	timer := time.NewTicker(tick)
	defer timer.Stop()
	var buf []domain.DiagnosticsEvent
	for {
		select {
		case <-a.diagStop:
			if len(buf) > 0 {
				a.emitDiagnosticBatch(buf)
			}
			return
		case ev := <-a.diagCh:
			buf = append(buf, ev)
			// burst fast-path: while the channel keeps flooding, ship arrays immediately
			for len(buf) >= 50 {
				drain := buf[:50]
				buf = buf[50:]
				a.emitDiagnosticBatch(drain)
			}
		case <-timer.C:
			if len(buf) == 0 {
				continue
			}
			a.emitDiagnosticBatch(buf)
			buf = nil
		}
	}
}

func (a *App) emitDiagnosticBatch(buf []domain.DiagnosticsEvent) {
	if len(buf) == 1 {
		a.emit(domain.EventDiagnosticsEntry, buf[0])
		return
	}
	a.emit(domain.EventDiagnosticsEntry, buf)
}

// ---------------------------------------------------------------------------
// auto-exit coordinator (docs/03 § 2.7)
// ---------------------------------------------------------------------------

// onJobsTerminated emits jobs:completed through the mapper, then runs the legacy gate: exit
// setting ON, not cancelled, queue drained with ALL jobs succeeded.
func (a *App) onJobsTerminated(ev domain.ConversionJobsTerminated) {
	// The § 5.3 wire emission of jobs:completed itself lives in the event adapters:
	// main.go's engineEmitter maps domain.ConversionJobsTerminated → jobsCompletedPayload (the
	// open-issue-#2 boundary mapper) when the engine pushes through Options.Emitter; the
	// fallback poller path (pollOnce) never fires on this callback. No double emission here.
	settings := a.currentSettings()
	a.mu.Lock()
	if settings == nil || !settings.ExitApplicationWhenConversionsFinished ||
		a.autoExitCancel || a.sessionEnding || a.counting {
		a.mu.Unlock()
		return
	}
	if !ev.AllConversionsSucceed {
		a.mu.Unlock() // failed jobs suppress auto-exit entirely (window stays open)
		return
	}
	a.counting = true
	a.countStop = make(chan struct{})
	stop := a.countStop
	duration := settings.DurationBetweenEndOfConversionsAndApplicationExit
	a.mu.Unlock()

	go a.countdownLoop(stop, duration)
}

// countdownLoop is the Application.xaml.cs:471-493 shape: broadcast, wait 1s, decrement while
// remaining > 0; final <= 0 broadcast; then shutdown (exit code = FirstErrorCode via
// FinalExitCode). Text rendering goes through domain.AutoExitMessage (the three catalog keys of
// docs/03 § 4.2), matching the legacy MainViewModel label semantics.
func (a *App) countdownLoop(stop chan struct{}, remaining float64) {
	for remaining > 0 {
		a.emit(domain.EventAutoExitCountdown, domain.CountdownEvent{
			RemainingSeconds: remaining,
			Cancelled:        false,
			Text:             domain.AutoExitMessage(remaining, a.T),
		})
		select {
		case <-stop:
			return
		case <-time.After(time.Second):
		}
		a.mu.Lock()
		cancelled := a.autoExitCancel || a.sessionEnding
		a.mu.Unlock()
		if cancelled {
			return
		}
		remaining--
	}
	a.emit(domain.EventAutoExitCountdown, domain.CountdownEvent{
		RemainingSeconds: remaining,
		Cancelled:        false,
		Text:             domain.AutoExitMessage(remaining, a.T),
	})
	a.mu.Lock()
	cancelled := a.autoExitCancel || a.sessionEnding
	a.mu.Unlock()
	if cancelled {
		return
	}
	a.requestQuit()
}

// requestQuit mirrors Application.AskForShutdown(). runtime.Quit cannot carry an exit code, so
// the code lives in exitRecorder and main.go exits with it after wails.Run unwinds.
func (a *App) requestQuit() {
	ctx := a.context()
	if ctx == nil {
		return
	}
	a.mu.Lock()
	a.quitRequested = true
	a.mu.Unlock()
	wailsrt.Quit(ctx)
}

// cancelAutoExitLocked implements Application.CancelAutoExit (docs/03 § 2.8): sticky flag +
// NaN-sentinel broadcast (CountdownEvent{Cancelled:true}, empty text). Triggers: ShowWindow of
// Settings/Diagnostics/Upgrade (legacy NavigationService) and the CancelAutoExit bound method
// (§ 6.5 UI interaction addition: pointer/key/wheel from the frontend).
func (a *App) cancelAutoExitLocked() bool {
	a.mu.Lock()
	if a.autoExitCancel {
		a.mu.Unlock()
		return false
	}
	a.autoExitCancel = true
	stop := a.countStop
	a.counting = false
	a.mu.Unlock()
	if stop != nil {
		select {
		case <-stop:
		default:
			close(stop)
		}
	}
	return true
}

// ---------------------------------------------------------------------------
// settings helpers shared by bound methods
// ---------------------------------------------------------------------------

func (a *App) currentSettings() *domain.Settings {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.settings
}

func (a *App) settingsPayload() *domain.Settings { return a.currentSettings() }

func (a *App) userSettingsPath() string {
	if a.deps.Store == nil {
		return `Settings.user.xml`
	}
	if p, err := a.deps.Store.Paths(); err == nil && p.UserSettingsXML != "" {
		return p.UserSettingsXML
	}
	return `Settings.user.xml`
}

// reloadSettings loads via StoreAPI and re-seeds the active locale.
func (a *App) reloadSettings(policy domain.CorruptPolicy) error {
	if a.deps.Store == nil {
		return fmt.Errorf("settings store not wired")
	}
	s, err := a.deps.Store.Load(a.contextOrBackground(), policy)
	a.mu.Lock()
	if s != nil {
		a.settings = s
		a.locale = a.detectLocaleLocked(s.ApplicationLanguageName)
	}
	a.mu.Unlock()
	return err
}

// detectLocaleLocked implements docs/03 § 5.3 auto-detection against the FROZEN catalog list:
// stored name exact match → OS culture exact → OS culture language prefix → "en".
func (a *App) detectLocaleLocked(stored string) string {
	locales := domain.Locales()
	if stored != "" {
		for _, l := range locales {
			if strings.EqualFold(l, stored) {
				return l
			}
		}
		if a.log != nil {
			a.log.Log("Can't find supported culture info for culture %s. Fallback to default culture.", stored)
		}
	}
	osCulture := systemLocaleName() // "" off-windows / on probe failure
	if osCulture != "" {
		for _, l := range locales {
			if strings.EqualFold(l, osCulture) {
				return l
			}
		}
		if i := strings.IndexAny(osCulture, "-_"); i > 0 {
			prefix := strings.ToLower(osCulture[:i])
			for _, l := range locales {
				if strings.EqualFold(l, prefix) {
					return l
				}
				if j := strings.IndexAny(l, "-_"); j > 0 && strings.EqualFold(l[:j], prefix) {
					return l
				}
			}
		}
		if a.log != nil {
			a.log.Log("Can't find supported culture info for culture %s. Fallback to default culture.", osCulture)
		}
	}
	return "en"
}

// ---------------------------------------------------------------------------
// batch pump (jobs:batch-updated + queue:summary)
// ---------------------------------------------------------------------------

// batchNotifier is an OPTIONAL engine enhancement (Worker B may push BatchProgressDTO directly
// with the documented terminal-transition immediacy). Without it, pollBatchLoop at the frozen
// domain.BatchFlushInterval delivers the same event contract through ServiceAPI alone.
type batchNotifier interface {
	OnBatch(func(domain.BatchProgressDTO))
}

func (a *App) startBatchPump() {
	a.pollStop = make(chan struct{})
	if a.deps.Engine == nil {
		return
	}
	if a.deps.NoBatchPoll {
		// The engine's own emitter (wired in main.go, with the jobs:completed mapper there)
		// publishes all queue events; polling would duplicate § 5.3 traffic.
		return
	}
	if n, ok := a.deps.Engine.(batchNotifier); ok {
		n.OnBatch(func(p domain.BatchProgressDTO) {
			a.emit(domain.EventJobsBatchUpdated, p)
			a.emit(domain.EventQueueSummary, p.Totals)
		})
		return
	}
	go a.pollBatchLoop()
}

func (a *App) pollBatchLoop() {
	ticker := time.NewTicker(domain.BatchFlushInterval)
	defer ticker.Stop()
	for {
		select {
		case <-a.pollStop:
			return
		case <-ticker.C:
		}
		a.pollOnce()
	}
}

func (a *App) pollOnce() {
	jobs := a.deps.Engine.Jobs()
	totals := a.deps.Engine.Summary()

	var changed []domain.JobDTO
	for _, j := range jobs {
		sig := fmt.Sprintf("%s|%v|%.4f|%s|%s", j.State, j.Cancelable, j.Progress, j.ErrorMessage, j.UserState)
		if a.lastSig[j.ID] != sig {
			a.lastSig[j.ID] = sig
			changed = append(changed, j)
		}
	}
	batchID := ""
	if len(changed) > 0 {
		batchID = changed[len(changed)-1].BatchID
		a.emit(domain.EventJobsBatchUpdated, domain.BatchProgressDTO{
			BatchID:     batchID,
			GeneratedAt: time.Now(),
			Jobs:        changed,
			Totals:      totals,
		})
	}
	activity := totals.Running > 0 || totals.Queued > 0
	drainEdge := totals.Total > 0 && totals.Running == 0 && totals.Queued == 0 && !a.seenDrain
	if len(changed) > 0 || activity || drainEdge {
		if drainEdge {
			a.seenDrain = true
		}
		if totals != a.lastTotal || len(changed) > 0 || drainEdge {
			a.emit(domain.EventQueueSummary, totals)
			a.lastTotal = totals
		}
	}
	if totals.Total == 0 {
		a.seenDrain = false
	}
}

// sortDiagnosticsTabs orders file names deterministically for GetDiagnosticsLogs tabs.
func sortDiagnosticsTabs(names []string) {
	sort.Strings(names)
}
