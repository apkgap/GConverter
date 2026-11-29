// GConverter (Go port of File Converter 2.2.0) — Wails v2 entry point (Worker C, docs/00 § 8
// pinned idiom).
//
// Headless fast-exit commands (--version / --register-shell-extension /
// --unregister-shell-extension / --post-install-init) and unknown-flag / missing-value aborts run
// BEFORE any WebView/Wails initialisation and exit with the legacy FirstErrorCode chain — zero
// window flash for CLI/MSI invocations. Everything else continues into wails.Run with the
// SingleInstanceLock unique id frozen by CRUSH.md § 1.
package main

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"github.com/apkgap/gconverter/internal/clipboard"
	"github.com/apkgap/gconverter/internal/config"
	"github.com/apkgap/gconverter/internal/converter"
	"github.com/apkgap/gconverter/internal/diagnostics"
	"github.com/apkgap/gconverter/internal/domain"
	"github.com/apkgap/gconverter/internal/engine"
	"github.com/apkgap/gconverter/internal/ipc"
	"github.com/apkgap/gconverter/internal/pathutil"
	"github.com/apkgap/gconverter/internal/shell"
)

// Both embeds MUST live in the root package (docs/00 § 8): //go:embed paths are relative to the
// containing file, and frontend/dist is not reachable from assets/.
//
//go:embed all:frontend/dist
var assets embed.FS

//go:embed assets/Settings.default.xml
var defaultSettingsXML []byte

//go:embed assets/i18n/*.json
var localeFS embed.FS

func main() {
	args := os.Args

	// Legacy v2.0.1 fix parity: AttachConsole(ATTACH_PARENT_PROCESS) so output written from a
	// windowsgui binary reaches the calling terminal for --version / CLI errors (§ 2.1).
	stdout, stderr := attachParentConsole()

	// 1. Parse (legacy loop verbatim semantics).
	res := ipc.ParseCommandLine(args, consoleLogf(stdout, stderr))

	// 2. Headless fast exit (NO WebView2, NO window).
	if res.IsHeadless() {
		logger := diagnostics.New(diagnostics.Options{})
		console := consoleLogf(stdout, stderr)
		logf := func(format string, args ...any) {
			console(format, args...)
			logger.Log(format, args...)
		}
		store := config.New(config.Options{
			EmbeddedDefaultSettings: defaultSettingsXML,
			Log:                     logf,
			LogError:                func(message string) { logf("Error: %s", message) },
		})
		deps := ipc.HeadlessDeps{
			Stdout:    stdout,
			Stderr:    stderr,
			Log:       logf,
			Store:     store,
			Installer: newInstaller(logf),
		}
		code, _ := ipc.RunHeadless(res, deps)
		logger.Flush()
		os.Exit(code)
	}

	// 3. Single-instance ingestion claim (Phase-3 D-6): bind \\.\pipe\GConverterIPC BEFORE
	//    any WebView/Wails init. The pipe claimant is the ONE primary; a loser forwards its own
	//    parsed batch to the winner and exits 0 without ever creating a window — this replaces
	//    reliance on Wails' mutex+FindWindow fold, which under a 25-process launcher burst lets
	//    several processes start full GUI instances that then die on the shared WebView2
	//    user-data lock (observed: 2B lost 76% of burst files).
	logger := diagnostics.New(diagnostics.Options{})
	app := NewApp(defaultSettingsXML, localeFS, AppDeps{Logger: logger, NoBatchPoll: true})
	app.SetCommandLine(res)
	if claim := app.ClaimIngestionEndpoint(); claim == ipc.ClaimBusy {
		if app.ForwardOwnBatch() {
			logger.Flush()
			os.Exit(domain.ExitOK)
		}
		// Live primary refused/died mid-forward: fall back to becoming the primary ourselves
		// (docs/03 § 6.1 — the pipe is supplementary, never a hard dependency).
	}

	// 4. GUI services (concrete worker wiring lives ONLY here — docs/00 § 12.1).
	sharedLog := app.Log() // emitting decorator: all logs reach diagnostics:entry + exit recorder

	store := config.New(config.Options{
		EmbeddedDefaultSettings: defaultSettingsXML,
		Log:                     sharedLog.Log,
		LogError:                sharedLog.Error,
	})
	template := pathutil.New()
	clip := clipboard.New()
	convReg := converter.NewRegistry(converter.RegistryOptions{
		Template: template,
		Logger:   sharedLog,
		HwAccel: func() domain.HardwareAccelMode {
			if s := app.currentSettings(); s != nil {
				return s.HardwareAccelerationMode
			}
			return domain.HwAccelOff
		},
	})
	queue := engine.New(engine.Options{
		Settings:          app.currentSettings,
		Template:          template,
		Converters:        convReg,
		Emitter:           engineEmitter{app: app},
		Clipboard:         clip,
		Logger:            sharedLog,
		ArchiveFolderName: func() string { return app.T("ConversionArchives") },
		// B1 batch fan (WebP/AVIF): one ffmpeg process per ≤25-file chunk by default.
		// GCONVERTER_NO_BATCH_FAN=1 restores the classic one-process-per-file path and
		// GCONVERTER_BATCH_MAX_FILES tunes the group cap — the documented A/B escape
		// hatch of docs/PERF_AB_REPORT.md (also usable by support for bisecting issues).
		BatchFanDisabled: strings.EqualFold(os.Getenv("GCONVERTER_NO_BATCH_FAN"), "1"),
		BatchMaxFiles:    batchMaxFilesFromEnv(),
	})
	installer := newInstaller(app.logf())

	app.Wire(AppDeps{
		Store:      store,
		Template:   template,
		Engine:     queue,
		Clipboard:  clip,
		Installer:  installer,
		Middleware: converter.Resolve, // frozen § 7.6 signature
	})

	// 5. Wails v2 host (pinned idiom — CRUSH.md § 1 Failure Mode 3).
	err := wails.Run(&options.App{
		Title:     "GConverter",
		Width:     960,
		Height:    680,
		MinWidth:  640,
		MinHeight: 480,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 0xF9, G: 0xF9, B: 0xF9, A: 0xFF}, // Metronic #F9F9F9 canvas
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               "GConverter-AF9B72B5-F4E4-44B0-A3D9-B55B748EFE90",
			OnSecondInstanceLaunch: app.OnSecondInstanceLaunch,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			// v2.10.2 verified field set; NO IconPath exists — the window icon comes from the
			// manifest resource (build/windows/icon.ico) at Phase-3 packaging (docs/00 § 8.1).
		},
		DragAndDrop: &options.DragAndDrop{EnableFileDrop: true},
		Bind: []interface{}{
			app,
		},
	})
	if err != nil {
		fmt.Fprintln(stderr, err)
		os.Exit(1)
	}
	// AskForShutdown parity: the process exit code is Debug.FirstErrorCode (§ 2.4).
	os.Exit(app.FinalExitCode())
}

// batchMaxFilesFromEnv reads the optional GCONVERTER_BATCH_MAX_FILES override for the B1
// batch-fan group cap (0/unset = engine default 25; 1 effectively disables grouping).
func batchMaxFilesFromEnv() int {
	if v := os.Getenv("GCONVERTER_BATCH_MAX_FILES"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			return n
		}
	}
	return 0
}

// newInstaller builds the registry-only context-menu installer from the running layout. The
// launcher is expected next to the main exe (build/bin layouts put them together).
func newInstaller(logf ipc.Logf) InstallerAPI {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		exe = "gconverter.exe"
	}
	launcher := filepath.Join(filepath.Dir(exe), "gconverter-launcher.exe")
	if _, statErr := os.Stat(launcher); statErr != nil {
		launcher = "" // BuildVerbTree falls back to direct main-exe verbs
	}
	i, ierr := shell.NewInstaller(domain.ShellPaths{
		Executable:      exe,
		Launcher:        launcher,
		RegistryKeyName: `HKCU\Software\GConverter`,
	})
	if ierr != nil {
		if logf != nil {
			logf("shell installer unavailable: %v", ierr)
		}
		return nil
	}
	return i
}

// engineEmitter routes the engine's § 5.3 events through the app and applies the open-issue-#2
// mapper at the frozen domain type boundary: ConversionJobsTerminated (no JSON tags → Wails would
// emit AllConversionsSucceed) becomes the frozen { allSucceed } payload without touching
// internal/domain (docs/00 § 12/§ 15 escape hatch — mapping lives at the App boundary).
type engineEmitter struct{ app *App }

func (e engineEmitter) Emit(event string, payload any) {
	if event == domain.EventJobsCompleted {
		if term, ok := payload.(domain.ConversionJobsTerminated); ok {
			payload = jobsCompletedPayload{AllSucceed: term.AllConversionsSucceed}
		}
	}
	e.app.emit(event, payload)
}

// consoleLogf writes parser diagnostics to the parent console (legacy Debug mirrored the MAIN
// thread only, errors in red on stderr; coded error lines render "(code 0x..)" upstream through
// ipc.ParseCommandLine's use of domain.ErrorText).
func consoleLogf(stdout, stderr *os.File) ipc.Logf {
	return func(format string, args ...any) {
		line := fmt.Sprintf(format, args...)
		if stringsHasPrefixError(line) {
			fmt.Fprintln(stderr, line)
			return
		}
		fmt.Fprintln(stdout, line)
	}
}

func stringsHasPrefixError(line string) bool {
	return len(line) > 6 && line[:6] == "Error:"
}
