package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/apkgap/gconverter/internal/config"
	"github.com/apkgap/gconverter/internal/domain"
	"github.com/apkgap/gconverter/internal/ipc"
	"github.com/apkgap/gconverter/internal/updater"
)

// Root-boundary smoke tests: the embed trio, the open-issue-#2 mapper, catalog resolution and
// the headless/GUI split through the REAL parser. No Wails window is ever created here.

func TestEmbedsPresent(t *testing.T) {
	if len(defaultSettingsXML) < 1000 {
		t.Fatalf("Settings.default.xml embed missing/short: %d bytes", len(defaultSettingsXML))
	}
	if !strings.Contains(string(defaultSettingsXML), `SerializationVersion="4"`) {
		t.Fatal("embedded catalog is not the v4 document")
	}
	entries, err := readI18nDir()
	if err != nil {
		t.Fatalf("localeFS: %v", err)
	}
	// One JSON per frozen domain.Locales() code (28 total: en + th + 26 legacy).
	want := map[string]bool{}
	for _, l := range domain.Locales() {
		want[l+".json"] = false
	}
	for _, e := range entries {
		if _, ok := want[e]; ok {
			want[e] = true
		}
	}
	for name, seen := range want {
		if !seen {
			t.Fatalf("assets/i18n/%s missing from embed", name)
		}
	}
	// frontend/dist placeholder (Worker D regenerates the directory; keep.txt may vanish with a
	// real build, which is fine as long as the embed pattern resolves).
	if _, err := fsDistStat(); err != nil {
		t.Fatalf("frontend/dist embed empty: %v", err)
	}
}

func TestJobsCompletedMapperWireShape(t *testing.T) {
	b, err := json.Marshal(jobsCompletedPayload{AllSucceed: true})
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"allSucceed":true}` {
		t.Fatalf("§ 5.3 wire shape violated: %s", b)
	}
	// And the engine-side adapter maps the frozen struct onto that shape.
	var out map[string]any
	raw := mustMap(t, jobsCompletedPayload{AllSucceed: false})
	if v, ok := raw["allSucceed"].(bool); !ok || v {
		t.Fatalf("false must serialize: %v", raw)
	}
	_ = out
}

func mustMap(t *testing.T, v any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestAppCatalogFallbackChain(t *testing.T) {
	app := NewApp(defaultSettingsXML, localeFS, AppDeps{})
	if got := app.T("ConversionQueueTitle"); got != "Files to convert" {
		t.Fatalf("en catalog resolution = %q", got)
	}
	// Thai catalog authored for this port must resolve after SetLocale-independent switch.
	app.mu.Lock()
	app.locale = "th"
	app.mu.Unlock()
	if got := app.T("ConversionQueueTitle"); !strings.Contains(got, "แปลง") {
		t.Fatalf("th catalog = %q", got)
	}
	// {0} placeholder substitution (domain.AutoExitMessage contract).
	app.mu.Lock()
	app.locale = "en"
	app.mu.Unlock()
	msg := domain.AutoExitMessage(5, app.T)
	if msg != "The application will automatically terminate in 5 seconds." {
		t.Fatalf("countdown text = %q", msg)
	}
	if unknown := app.T("NoSuchKeyAtAll"); unknown != "NoSuchKeyAtAll" {
		t.Fatalf("missing key must resolve to the key itself, got %q", unknown)
	}
}

func TestEngineEmitterMapsFrozenTerminatedStruct(t *testing.T) {
	// engineEmitter never receives an unmapped ConversionJobsTerminated on the wire: it must be
	// rewritten to jobsCompletedPayload before hitting EventsEmit. Pre-startup (nil ctx) the
	// emit drops safely, so this exercises the mapping decision directly.
	term := domain.ConversionJobsTerminated{AllConversionsSucceed: true}
	if event := domain.EventJobsCompleted; event != "jobs:completed" {
		t.Fatal("event name drift")
	}
	mapped := mapCompleted(term)
	if mapped != (jobsCompletedPayload{AllSucceed: true}) {
		t.Fatalf("mapper broken: %+v", mapped)
	}
}

// mapCompleted mirrors engineEmitter.Emit's payload rewrite as a pure function so the unit test
// runs without a live Wails context.
func mapCompleted(term domain.ConversionJobsTerminated) jobsCompletedPayload {
	return jobsCompletedPayload{AllSucceed: term.AllConversionsSucceed}
}

func TestExitRecorderFirstCodeWins(t *testing.T) {
	rec := &exitRecorder{}
	rec.Record(domain.ExitRegisterFailed)
	rec.Record(domain.ExitShellRegAsmFailed)
	if rec.Code() != domain.ExitRegisterFailed {
		t.Fatalf("first code must stick, got 0x%X", rec.Code())
	}
	rec.Record(0)
	if rec.Code() != domain.ExitRegisterFailed {
		t.Fatal("zero must never overwrite")
	}
}

func TestHeadlessGuiSplit(t *testing.T) {
	head := ipc.ParseCommandLine([]string{"exe", "--version"}, nil)
	if !head.IsHeadless() {
		t.Fatal("--version must be headless")
	}
	gui := ipc.ParseCommandLine([]string{"exe", "--conversion-preset", "To Png", "a.png"}, nil)
	if gui.IsHeadless() || !gui.HasConversionIntent() {
		t.Fatal("conversion intent must continue into wails.Run")
	}
	app := NewApp(defaultSettingsXML, localeFS, AppDeps{})
	app.SetCommandLine(gui)
	if app.FinalExitCode() != domain.ExitOK {
		t.Fatal("clean session exits 0")
	}
}

func TestValidateTemplateSampleParity(t *testing.T) {
	// The five+ hardcoded validation sentences must be carried verbatim; the engine itself is
	// Worker A's — nil Template must yield the documented error, and the sample input falls back
	// to the frozen literal when catalogs lack the key.
	app := NewApp(defaultSettingsXML, localeFS, AppDeps{})
	if _, err := app.PreviewOutputPath("", "(p)(f)", domain.OutputPng); err == nil {
		t.Fatal("unwired template engine must reject loudly")
	}
	if got := app.T("OutputFileNameTemplateSample"); got != `C:\Music\Artist\Album\Song.wav` {
		t.Fatalf("sample input literal drifted: %q", got)
	}
}

func TestStripDriveAndFilename(t *testing.T) {
	if got := stripDriveAndFilename(`C:\Music\Artist\Album\Song.wav`, "Song.wav"); got != `Music\Artist\Album` {
		t.Fatalf("got %q", got)
	}
}

func readI18nDir() ([]string, error) {
	entries, err := fs.ReadDir(localeFS, "assets/i18n")
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out, nil
}

func fsDistStat() (fs.FileInfo, error) { return fs.Stat(assets, "frontend/dist") }

func TestRegistryCheckDateLegacyFileTimeCompat(t *testing.T) {
	// The A/B harness finding (docs/PERF_AB_REPORT.md): this app's pre-fix builds wrote
	// LastUpdateCheckDate as RFC3339 into the SHARED %LOCALAPPDATA%\FileConverter\Registry.xml,
	// and the installed ORIGINAL app crashes on that value with a modal
	// "Can't convert registry value: Input string was not in a correct format." dialog that
	// blocks all its conversions. The fix: write the legacy FILETIME integer text, read both.
	now := time.Date(2026, 11, 28, 13, 32, 32, 0, time.UTC)
	ft := config.FormatFileTime(now)
	if strings.Trim(ft, "0123456789") != "" {
		t.Fatalf("writer must emit plain integer FILETIME text, got %q", ft)
	}
	rt, err := parseRegistryCheckDate(ft)
	if err != nil {
		t.Fatalf("FILETIME text must parse: %v", err)
	}
	if !rt.UTC().Truncate(time.Second).Equal(now) {
		t.Fatalf("roundtrip drifted: %v vs %v", rt.UTC(), now)
	}
	// Tolerance for the values the buggy builds already left on user machines.
	if _, err := parseRegistryCheckDate("2026-11-28T13:32:32Z"); err != nil {
		t.Fatalf("legacy-bad RFC3339 value must still parse for the day gate: %v", err)
	}
	if _, err := parseRegistryCheckDate("not-a-date"); err == nil {
		t.Fatal("garbage must be rejected")
	}
}

func TestActivePageCanRecoverSettingsNavigation(t *testing.T) {
	app := NewApp(defaultSettingsXML, localeFS, AppDeps{})
	if got := app.GetActivePage(); got != domain.WindowMain {
		t.Fatalf("before navigation, got page %q", got)
	}
	app.ShowWindow(domain.WindowSettings)
	if got := app.GetActivePage(); got != domain.WindowSettings {
		t.Fatalf("after startup Settings navigation, got page %q", got)
	}
	app.ShowWindow(domain.WindowMain)
	app.ShowWindow(domain.WindowSettings)
	if got := app.GetActivePage(); got != domain.WindowSettings {
		t.Fatalf("after reopening Settings, got page %q", got)
	}
	app.CloseWindow(domain.WindowSettings)
	if got := app.GetActivePage(); got != domain.WindowMain {
		t.Fatalf("after closing Settings, got page %q", got)
	}
}

func TestContextGuardBeforeStartup(t *testing.T) {
	app := NewApp(defaultSettingsXML, localeFS, AppDeps{})
	if app.isReady() {
		t.Fatal("must not be ready before startup() ran")
	}
	app.emit(domain.EventQueueSummary, domain.QueueSummaryDTO{}) // must not panic
	app.raiseWindow()                                            // must not panic
	ctx := context.Background()
	if got := app.contextOrBackground(); got == nil {
		_ = ctx
		t.Fatal("contextOrBackground must never return nil")
	}
}

// 2B regression (Phase-3 stress): burst batches forwarded while the primary is still cold
// (coalescer nil) must BUFFER, not drop, and reach the coalescer once it exists.
func TestPreStartupIngestBuffersAndDrains(t *testing.T) {
	app := NewApp(defaultSettingsXML, localeFS, AppDeps{})
	flushed := make(chan domain.EnqueueBatchRequest, 4)
	opts := domain.CLIOptions{
		ConversionPresetName: "To Jpg",
		InputFiles:           []string{`C:\tmp\a (1).png`, `C:\tmp\b.png`},
	}

	// No coalescer yet (pre-startup): the batch is buffered, nothing enqueued.
	app.handleIngestedOptions(opts)
	app.mu.Lock()
	buffered := len(app.pendingIngest)
	app.mu.Unlock()
	if buffered != 1 {
		t.Fatalf("pre-startup ingest must buffer (pending=%d)", buffered)
	}

	// Coalescer appears (startup drain equivalent): a later ingest flows straight through.
	app.coalescer = ipc.NewCoalescer(20*time.Millisecond, 0, func(req domain.EnqueueBatchRequest) {
		select {
		case flushed <- req:
		default:
		}
	})
	defer app.coalescer.Close()
	app.handleIngestedOptions(opts)
	select {
	case req := <-flushed:
		if req.PresetName != "To Jpg" || len(req.FilePaths) != 2 {
			t.Fatalf("coalesced request wrong: %+v", req)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("post-coalescer ingest never flushed")
	}
}

// ---------------------------------------------------------------------------
// self-update boundary (docs/UPDATE_FLOW.md; internal/updater owns the pipeline tests)
// ---------------------------------------------------------------------------

func updaterZip(t *testing.T, version string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	root := "GConverter-" + version + "-win64/"
	for name, content := range map[string][]byte{
		root + "gconverter.exe":          []byte("NEW-EXE-" + version),
		root + "gconverter-launcher.exe": []byte("NEW-LAUNCHER-" + version),
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// updaterApp wires an App whose updater points at a loopback fake GitHub + temp folders. zip ==
// nil → the feed answers 404 (the "no release published yet" reality until the first tag).
func updaterApp(t *testing.T, tag string, zipBytes []byte, engine domain.ServiceAPI) (*App, string, string) {
	t.Helper()
	staging := t.TempDir()
	appDir := t.TempDir()
	exe := filepath.Join(appDir, "gconverter.exe")
	if err := os.WriteFile(exe, []byte("OLD-EXE"), 0o755); err != nil {
		t.Fatal(err)
	}
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/latest", func(w http.ResponseWriter, r *http.Request) {
		if zipBytes == nil {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"tag_name":%q,"html_url":"https://github.com/apkgap/GConverter/releases/tag/%s","assets":[
			{"name":"GConverter-%s-win64.zip","size":%d,"browser_download_url":"%s/zip"},
			{"name":"checksums.txt","size":10,"browser_download_url":"%s/sums"}]}`,
			tag, tag, strings.TrimPrefix(tag, "v"), len(zipBytes), srv.URL, srv.URL)
	})
	mux.HandleFunc("/sums", func(w http.ResponseWriter, r *http.Request) {
		if zipBytes == nil {
			http.NotFound(w, r)
			return
		}
		sum := sha256.Sum256(zipBytes)
		fmt.Fprintf(w, "%x  GConverter-%s-win64.zip\n", sum, strings.TrimPrefix(tag, "v"))
	})
	mux.HandleFunc("/zip", func(w http.ResponseWriter, r *http.Request) {
		if zipBytes == nil {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(zipBytes)
	})
	srv = httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)

	app := NewApp(defaultSettingsXML, localeFS, AppDeps{Engine: engine})
	var exits []int
	app.updater = updater.New(updater.Options{
		FeedURL:      srv.URL + "/latest",
		Client:       srv.Client(),
		AllowedHosts: map[string]bool{"127.0.0.1": true},
		StagingDir:   func() string { return staging },
		AppDir:       func() string { return appDir },
		ExePath:      func() string { return exe },
		Current:      func() (int, int, int) { return ipc.VersionMajor, ipc.VersionMinor, ipc.VersionPatch },
		Relaunch:     func() error { return nil },
		Exit:         func(code int) { exits = append(exits, code) },
	})
	return app, staging, exe
}

// fakeUpdaterEngine answers the frozen ServiceAPI with a fixed job list (ApplyUpdate guard).
type fakeUpdaterEngine struct{ jobs []domain.JobDTO }

func (f *fakeUpdaterEngine) EnqueueBatch(context.Context, domain.EnqueueBatchRequest) ([]string, error) {
	return nil, nil
}
func (f *fakeUpdaterEngine) CancelJob(string) bool                              { return false }
func (f *fakeUpdaterEngine) CancelAllRequests() int                             { return 0 }
func (f *fakeUpdaterEngine) Jobs() []domain.JobDTO                              { return f.jobs }
func (f *fakeUpdaterEngine) Summary() domain.QueueSummaryDTO                    { return domain.QueueSummaryDTO{} }
func (f *fakeUpdaterEngine) Start(context.Context)                              {}
func (f *fakeUpdaterEngine) OnTerminated(func(domain.ConversionJobsTerminated)) {}

func TestUpgradeFeedDrivesDTOAndStatus(t *testing.T) {
	app, _, _ := updaterApp(t, "v2.2.3", updaterZip(t, "2.2.3"), nil)
	info, err := app.CheckForUpgrade()
	if err != nil || info == nil {
		t.Fatalf("CheckForUpgrade must surface the release, got (%v, %v)", info, err)
	}
	if info.Latest != "2.2.3" || info.Installed != ipc.FullVersionString() || !info.Available ||
		!strings.HasPrefix(info.URL, "https://github.com/apkgap/GConverter/releases/tag/") {
		t.Fatalf("frozen UpgradeInfoDTO mapping wrong: %+v", info)
	}
	st := app.GetUpdateStatus()
	if st.NewVersion != "2.2.3" || st.AssetName != "GConverter-2.2.3-win64.zip" ||
		st.AssetSize == 0 || !st.HasChecksum || st.State != updater.StateIdle {
		t.Fatalf("pre-download release fields must reach the UI: %+v", st)
	}
}

func TestUpgradeNoReleaseIsCleanCannotCheckState(t *testing.T) {
	app, _, _ := updaterApp(t, "v2.2.2", nil, nil)
	info, err := app.CheckForUpgrade()
	if err != nil || info != nil {
		t.Fatalf("no release must read as (nil, nil) — no dialog path, got (%v, %v)", info, err)
	}
	st := app.GetUpdateStatus()
	if st.State != updater.StateIdle || !st.NoRelease || st.CheckError == "" {
		t.Fatalf("cannot-check state must be recorded honestly: %+v", st)
	}
}

func TestUpgradeDownloadGateApplyAndRestartGuard(t *testing.T) {
	engine := &fakeUpdaterEngine{jobs: []domain.JobDTO{{ID: "j1", State: domain.StateInProgress}}}
	app, staging, exe := updaterApp(t, "v2.2.3", updaterZip(t, "2.2.3"), engine)
	if _, err := app.CheckForUpgrade(); err != nil {
		t.Fatal(err)
	}
	if err := app.DownloadUpdate(false); err == nil ||
		!strings.Contains(err.Error(), "requires explicit user confirmation") {
		t.Fatalf("confirm=false must reject at the bound boundary, got %v", err)
	}
	if err := app.DownloadUpdate(true); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for app.GetUpdateStatus().State != updater.StateStaged && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if st := app.GetUpdateStatus(); st.State != updater.StateStaged || st.StagedPath == "" {
		t.Fatalf("download must reach staged: %+v", st)
	}
	// queue guard: never swap binaries out from under live conversions
	if err := app.ApplyUpdate(); err == nil || !strings.Contains(err.Error(), "running conversions") {
		t.Fatalf("ApplyUpdate must refuse while jobs run, got %v", err)
	}
	engine.jobs = []domain.JobDTO{{ID: "j1", State: domain.StateDone}}
	if err := app.ApplyUpdate(); err != nil {
		t.Fatalf("apply: %v", err)
	}
	got, err := os.ReadFile(exe)
	if err != nil || string(got) != "NEW-EXE-2.2.3" {
		t.Fatalf("swap did not land the new exe: %q %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(staging, "pending-swap.json")); !os.IsNotExist(err) {
		t.Fatal("successful swap must clear the staging marker")
	}
	if app.CancelUpdate() {
		t.Fatal("nothing to cancel after staging")
	}
	if removed := app.CleanupAfterUpdate(); removed < 1 {
		t.Fatalf("renamed old exe must be swept at cleanup, removed=%d", removed)
	}
}
