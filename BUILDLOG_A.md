# BUILDLOG_A — Worker A (config / pathutil / diagnostics) crash-resume checkpoint

Session: 2026-11-28. Module github.com/apkgap/file-converter-go (go 1.22.0, toolchain
go1.27.4 windows/amd64, CGO_ENABLED=0 rule honored).
Write scope honored: internal/config/**, internal/pathutil/**, internal/diagnostics/**,
this file ONLY. No shared file (go.mod/go.sum, domain, main.go, app.go, assets/, frontend/,
FileConverter/) was modified — `git -C FileConverter status --short` empty (gate below).

## Status: ✅ COMPLETE — all three packages implemented, tested, gates green (except -race, blocked by missing C toolchain, recorded verbatim below)

## Files created

```
internal/config/
  doc.go             package law + open-issue #3/#6 provenance
  xml.go             XML v4 wire types + custom decode/encode (never touches domain)
  migration.go       R1–R3 version-gated migrator + R10 stamp helper
  store.go           domain.StoreAPI: load/merge/save-temp-move/post-install/CRUD/folders
  registry.go        Registry.xml codec + FILETIME conversions
  hkcu.go            HKCU access surface (Path, DisplayPresetIcons read AND writer)
  hkcu_windows.go    x/sys advapi32 lazy bindings (RegCreateKeyEx/SetValueEx/DeleteTree)
  hkcu_other.go      non-Windows stubs
  testdata/golden_catalog.json   76-row golden table (python-generated from the real XML)
  xml_test.go  store_test.go  migration_test.go
internal/pathutil/
  doc.go             package law
  path.go            regex set, FileName/Drive/Folders/IsPathValid/UniquePath(reservations)/
                     CreateFolders/CDATrackNumber/OnCD/Category
  template.go        Render — all 24 token forms, docs/02 § 5.1 order of operations,
                     C#-custom-date-format → Go translation table + sanitize
  folders.go         known-folder resolution ($HOME fallback)
  folders_windows.go SHGetKnownFolderPath (shell32 lazy) + GetDriveTypeW CD probe
  folders_other.go   non-Windows stubs
  pathutil_test.go   24-token fixtures, Thai/CJK/emoji/UNC/paren-space, 500-goroutine
                     UniquePath collision test, IsPathValid gap pinning
internal/diagnostics/
  doc.go             package law (layout + ring decision)
  logger.go          domain.Logger impl: mutex, 5000-ring, per-thread tabs, first-error-wins
  file.go            append-only Diagnostics.log (legacy header/raw-line/CRLF/flush-per-line)
  emitter.go         Tabs() → domain.DiagnosticsTabDTO + WailsSink alias for Worker C
  logger_test.go     format, coded errors, ring eviction, 64×200 concurrent writers + readers
```

## Reading log (all mandatory docs read before code)

AGENTS.md, CRUSH.md, PROGRESS.md (open issues #3/#6), docs/00 in full, docs/02 in full,
docs/03 § 4.5, internal/domain (frozen contract), legacy: Settings.cs, PathHelpers.cs (both),
XmlHelpers.cs (app; extension impl via docs/02 § 2.1), Registry.cs, SettingsService.cs,
SettingsService.Migration.cs, ConversionPreset.cs (serde + setters + hook + seed table),
Diagnostics/Debug.cs, Diagnostics/DiagnosticsData.cs, FileConverterExtension.cs:45-62,
PresetSamples/*.xml (3), assets/{assets.go, Settings.default.xml byte style}, go.mod.
Catalog facts machine-verified before coding: 76 presets, first "To Mkv", last
"Tempo - Pitch/To Mp3 (pitched +1st)", Mp4 11, folder groups 28/8/8/5/5/9/9/4.

## Decisions & deviations vs docs/00 + docs/02 (esp. XML wire-format)

1. **Wire types inside internal/config (open issue #3)**: `wireSettings/wirePreset/wireSetting/
   wireRegistry/wirePresets` carry the legacy shape; `encoding/xml` cannot express
   `<Settings Key Value/>` map pairs, the `<ConversionPreset>` element name, or the
   attribute-only root overrides — `internal/domain` was NOT edited (verified below).
2. **`,attr,required` is NOT enforced by encoding/xml on this toolchain (empirically verified)**:
   Key/Value presence is modeled with `*string` and enforced manually → a `<Settings>` child
   missing either attribute fails the whole load (ArgumentNullException parity,
   ConversionPreset.cs:329-337). `Key=""` likewise.
3. **Byte-level writer emulation of .NET XmlSerializer/XmlWriter**: `<?xml version="1.0"
   encoding="utf-8"?>` + CRLF line breaks + 4-space indent + no trailing newline;
   `xmlns:xsd`/`xmlns:xsi` emitted as first root attributes; `<X …/>` self-close with space for
   attribute-only/empty elements; `&#34;` post-replaced with `&quot;` (Go emits numeric;
   XmlWriter and every legacy file use &quot;); `&#39;` unescaped to `'` (XmlWriter does not
   escape apostrophes). Root attribute order = xmlns,xmlns,SerializationVersion (matches
   Settings.default.xml:2). Element write order = Settings.cs property declaration order
   (docs/02 § 2.2 machine order); per-preset child order = attrs Name/OutputType/
   IsDefaultSettings then InputTypes*, InputPostConversionAction, Settings*,
   OutputFileNameTemplate.
4. **Settings-key write order = InitializeDefaultSettings seed order per OutputType**
   (docs/02 § 2.4 table). Because XML pairs only overwrite already-seeded keys (unknown are
   dropped), this reproduces the legacy Dictionary insertion order exactly; any key outside the
   seed set (only pre-Clean) is appended lexicographically for determinism.
5. **SerializationVersion absent ⇒ 0 ⇒ migration chain** per docs/02 § 4.1 / domain comment.
   (Literal C# property initializer `= Version` would keep 4; the blueprint rules, and PROGRESS
   #3-era docs, state 0 — spec wins, documented.)
6. **Decode-time hardening faithful to the serializer**: OutputType absent/unknown/"None" ⇒ load
   error ("Missing default settings for type None" via domain.ErrMissingDefaultSettings);
   absent `<InputTypes>` ⇒ load error (legacy NullReferenceException in
   OnDeserializationComplete); unknown enum text anywhere ⇒ load error (case-sensitive Enum
   parse parity); unknown app-level child elements ignored (XmlSerializer parity).
7. **ApplicationLanguageName**: unknown non-empty culture ⇒ fallback "en" + (Worker C can log)
   INSTEAD of the legacy CultureNotFoundException killing the load. Deviation chosen for user
   data safety because the Go locale list is the static domain.Locales() (docs/00 § 9), not a
   satellite-folder probe.
8. **Migration pipeline executed in C# order**: decode (R4 Bitrate→AudioBitrate,
   R5 Encoding→AudioEncodingMode verbatim, R6 relevance pruning, R7 lowercase+coerce,
   R8 clamp) → version-gated R1 (<=2; only when Enum.TryParse fails; only the 4 spaced labels;
   parseable incl. numeric text untouched; unknown junk kept) / R2+R3 (<=3; comma→dot only when
   key present; write still passes through relevance) → R10 stamp (normal Load path: migrate +
   log "has been imported" + IMMEDIATE save; post-install path: stamp, save once at the end).
   docs/00 § 10 lists R7/R8 after R1–R3; the two groups are disjoint in effect (keys vs
   InputTypes/duration), so legacy call order was kept.
9. **Save flow**: Clean() → marshal → `Settings.temp.xml` → os.Rename over `Settings.user.xml`
   (Windows MoveFileEx replace semantics). Brief mandates temp+move; legacy used File.Copy+
   Delete (same crash-safety intent, weaker); rename additionally leaves no zero-length window.
   On rename failure the temp file is KEPT (legacy parity, SettingsService.cs:195 comment).
10. **Default catalog resolution order**: user file → install-dir `Settings.default.xml`
    (dir of running exe) → embedded bytes (passed in via Options.EmbeddedDefaultSettings;
    the //go:embed itself lives in assets/assets.go / main.go per docs/00 § 8 — config does
    not duplicate the catalog file) → dev-checkout relative `../../assets/Settings.default.xml`.
    First run never writes the user file (docs/02 § 1.4).
11. **CorruptPolicy**: CorruptAsk == CorruptFail here — the sentinel ErrCorruptUserSettings
    carries the verbatim legacy dialog text so Worker C/frontend can render Yes/No and re-call
    Load(CorruptDeleteAndRebuild); no UI in this package (interface doc's own instruction).
12. **PostInstallInit**: defaults first; corrupt user file silently deleted (no dialog on this
    path); migration without immediate save; DropDefaultFlaggedPresets; MergeDefaults (whole-
    preset, first wins, user shadows defaults); single save. (bool, error) per StoreAPI; the
    caller maps false→0x0F.
13. **Registry.xml**: save-on-write instead of finalizer-only (legacy GC-timing data loss,
    docs/02 App-A.5); duplicate keys keep FIRST with the legacy "Ignore registry entry {k}."
    log line handed to the injected logger; corrupt file ⇒ empty store + "Fail to load
    registry. …" log, never auto-deleted (legacy parity). FILETIME helpers included.
14. **HKCU (open issue #6)**: values are only ever read as strings — missing key, missing value,
    or non-REG_SZ type ⇒ ("", false, nil) (no legacy-style throw); DisplayPresetIcons missing ⇒
    false and **SetDisplayPresetIcons(bool) writer ADDED** (REG_SZ "True"/"False", accepted by
    the legacy case-insensitive bool.TryParse reader) so the Settings toggle persists.
    RegCreateKeyEx/RegSetValueEx/RegDeleteTree are not wrapped in x/sys v0.30.0 → bound via
    NewLazySystemDLL("advapi32") (pinned deps untouched; zero new modules).
15. **TemplateAPI**: Render returns `(string, error)` — the legacy in-band guard string becomes
    domain.ErrInvalidInputPathArg (exact text "Invalid input file path (argument 0).");
    extension-less input emulates the C# Substring(1) ArgumentOutOfRangeException as an error.
    Progressive replacement fidelity pinned by a test: a folder literally named "(f)" injected
    by `(p)` in step a IS re-replaced by step b (that is what C# does).
16. **(dN)/(DN)**: token = `len(dirs)-1-index`, loop index 0→end (high numbers first);
    `(d{depth-1})` renders the bare drive token "C:" (no trailing slash); out-of-range survive;
    UNC yields leading empty segments; empty segments substitute empty strings.
17. **Date family**: C# custom-format subset implemented as a token walker (table in
    template.go doc; single H zero-pads — documented micro-gap), empty format = general
    "M/d/yyyy h:mm:ss tt"; sanitize renders '/'→'-' ':'→''' on the output only.
18. **GenerateUniquePath**: variadic blacklist covers both legacy overloads; exact ordinal
    case-sensitive blacklist compare; File.Exists semantics only (directories never block,
    matching the legacy quirk); counter starts at " (2)"; PLUS a mutex-guarded reservation set
    so 500 concurrent jobs yield 500 distinct paths (verified by test). ReleaseReservation/
    ResetReservations exposed for batch cleanup.
19. **IsPathValid gaps inherited verbatim (documented in code + tests)**: no reserved-device-name
    check, no MAX_PATH, no trailing-dot/space rule — CON.txt passes, 300-char paths pass,
    exactly like the legacy regex.
20. **OnCD** replaces the closed Ripper.dll GetCDDriveLetters with GetDriveTypeW(letter":\")
    == DRIVE_CDROM(5) (same membership result, cheaper); known folders via
    SHGetKnownFolderPath (OneDrive redirection parity per docs/02 § 5.1 step 8), $HOME fallback
    off-Windows; CDATrackNumber case-sensitive regex, no-match ⇒ error (FormatException parity).
21. **diagnostics layout**: one append-only `%LOCALAPPDATA%\FileConverter\Diagnostics.log`
    (Worker-A brief) instead of the legacy per-run `Diagnostics-HhMmSs\Diagnostics{id}.log`
    folder; format is legacy: header "<long date> <long time>" (en-US invariant) + raw message
    lines (no per-line timestamps, "Error: " prefix already in text), CRLF, flush per line;
    restarts append a fresh header. Legacy 1-day-old Diagnostics-* cleanup is N/A (no folders);
    Worker C may add housekeeping over the single file if desired.
22. **Ring buffer 5000** (brief) vs legacy unbounded list (docs/00 § 13) — documented deviation;
    the FILE stays unbounded so no information is lost, `Options.RingSize` configurable,
    chronological order preserved across wrap.
23. **Logger is dialog-free**: `Error(msg)` = legacy no-code LogError path minus the WPF
    MessageBox (frontend raises dialogs from the sink events). `ErrorCode` implements
    FirstErrorCode (first non-zero code wins; `FirstErrorCode()` is what the process returns;
    `domain.ErrorText` rendering "(code 0xB)" uppercase-hex verified).
24. **gofmt/whitespace**: all files formatted; no edits outside scope; `internal/domain`
    untouched (verified: `git -C FileConverter status --short` empty, domain files unmodified
    this session — they were not opened for write).

## Gate outputs (verbatim, from `file-converter-go/`)

### gate 1 — build + vet

```text
$ go build ./internal/...
(exit 0 — includes B/C packages after their fixes; earlier transient failure in
 internal/engine/cancel.go belonged to Worker B and self-resolved; NEVER edited by A)

$ go vet ./internal/config/... ./internal/pathutil/... ./internal/diagnostics/...
(exit 0)
```

### gate 2 — tests (race blocked, recorded verbatim)

```text
$ go test -race -count=1 ./internal/config/... ./internal/pathutil/... ./internal/diagnostics/...
go: -race requires cgo; enable cgo by setting CGO_ENABLED=1

$ CGO_ENABLED=1 go test -race -count=1 ./internal/diagnostics/...
# runtime/cgo
cgo: C compiler "gcc" not found: exec: "gcc": executable file not found in %PATH%
FAIL	github.com/apkgap/file-converter-go/internal/diagnostics [build failed]
```

No C toolchain exists on this machine and the project rule is CGO_ENABLED=0, so `-race` is
unavailable. Compensation: the concurrency-sensitive tests were run repeatedly in normal mode
(`-count=5`/`-count=3`, all `ok`): 500-goroutine UniquePath collision test, 64×200 concurrent
logger writers with live Snapshot/Threads readers, store/registry mutex paths.

```text
$ go test -count=1 ./internal/config/... ./internal/pathutil/... ./internal/diagnostics/...
ok  	github.com/apkgap/file-converter-go/internal/config	0.717s
ok  	github.com/apkgap/file-converter-go/internal/pathutil	1.557s
ok  	github.com/apkgap/file-converter-go/internal/diagnostics	6.523s

test counts (go test -v): config 39 pass / 1 skip / 0 fail
                         pathutil 16 pass / 0 skip / 0 fail
                         diagnostics 12 pass / 0 skip / 0 fail
                         TOTAL 67 pass, 1 skip, 0 fail
(the single SKIP is TestPostInstallInitFailsWithoutAnyDefaults — skipped because the dev
checkout fallback file IS present; it fires only when no default catalog exists at all.)
```

### gate 3 — anti-slop self-scan

Grep over all files in the three packages for
`TODO|FIXME|not implemented|omitted for brevity|placeholder|rest of code|same as above|ฯลฯ|ทำนองเดียวกัน`
→ **0 hits**; secondary scan for truncation comments (`// … ...`) and `etc.` → 0 remaining
after two doc-comment rewrites (full namespace strings / exhaustive type lists).

### gate 4 — legacy read-only integrity

```text
$ git -C FileConverter status --short
(empty)
```

## Notes for Worker C (constructors + exact API surface)

```go
// config (domain.StoreAPI + extras)
store := config.New(config.Options{
    EmbeddedDefaultSettings: defaultSettingsXML, // //go:embed in main.go (assets byte slice)
    // optional test overrides: LocalAppDataDir, ExePath, HKCUSubkey,
    Log:      func(f string, a ...interface{}) { logger.Log(f, a...) },   // any sink you like
    LogError: func(m string) { logger.Error(m) },
})
var _ domain.StoreAPI = store
// extras you asked for in app.go:
store.Current() *domain.Settings            // SettingsService.Settings singleton face
store.PresetByFullName(name) *domain.Preset // case-sensitive GetPresetFromName
store.AddPreset / SavePreset(upsert) / DeletePreset(first match)→bool /
RenamePreset(old,new)→ErrPresetNameExists on dup
store.UniquePresetName(folderPrefix,"New preset") / store.UniqueFolderName(parent,"New folder")
config.FolderPaths(presets) / config.PresetsInFolder(presets,folder,recursive)
config.Merge(dst,src) / config.Clean(s)     // free-function faces of Settings.Merge/Clean
store.HKCUString(name)(string,bool,error) / SetHKCUString / InstallPath / SetInstallPath /
DisplayPresetIcons()bool / SetDisplayPresetIcons(bool)error / config.ParseLegacyBool
config.EncodeRegistry / LoadRegistryFile / ParseFileTime / FormatFileTime (upgrade service)
Sentinels: ErrCorruptUserSettings (→ dialog; then re-Load with CorruptDeleteAndRebuild),
ErrDefaultSettingsMissing (→ 0x04/0x0F mapping), ErrNilSettings, ErrPresetNameExists.
Save/Load already implement Clean + temp-move + migrate-and-persist; do NOT re-clean.

// pathutil (domain.TemplateAPI)
eng := pathutil.New() // known folders + clock OS-default; override eng.KnownFolder/eng.Now in tests
var _ domain.TemplateAPI = eng
eng.ReleaseReservation(path) / eng.ResetReservations() / eng.Reserved(path)
pathutil.Category(ext) == domain.CategoryOf(ext)

// diagnostics (domain.Logger)
log := diagnostics.New(diagnostics.Options{
    Sink: func(e domain.DiagnosticsEvent) { runtime.EventsEmit(ctx, domain.EventDiagnosticsEntry, e) }, // YOUR 20Hz throttle lives here
    Console: mirror,        // optional; default-thread entries only (legacy behavior)
})
var _ domain.Logger = log
log.FirstErrorCode() int     // → process exit code (Application.xaml.cs:81 parity)
log.ResetFirstErrorCode()    // Go-only helper
log.Tabs() []domain.DiagnosticsTabDTO // GetDiagnosticsLogs
log.Close() error            // OnExit "Diagnostics manager released correctly." moment
log.LogDir() (string,error)  // creates %LOCALAPPDATA%\FileConverter when needed
```

Wire facts: the Store and the Logger both default to `%LOCALAPPDATA%\FileConverter` — the Store
creates it in Paths(), the Logger creates it on first write/LogDir. Worker C constructs the
Logger FIRST and passes its methods into config.Options.Log/LogError so migration and registry
lines reach the diagnostics view.
