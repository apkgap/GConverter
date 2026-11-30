# BUILDLOG_C — Worker C (Wails host · CLI · IPC · shell integration · i18n)

Crash-resume checkpoint. Machine may die mid-build; this file records what is DONE + VERIFIED,
what is IN PROGRESS, and the exact gate commands. All paths relative to `file-converter-go/`.

Status stamps: 2026-11-28 session.

## Deliverable tracker

| # | Deliverable | State | Evidence |
|---|---|---|---|
| 1 | `internal/ipc/cli.go` legacy-parity parser + headless fast-exit | ✅ done + tested | `go test ./internal/ipc/...` green (table tests incl. 0x01/0x02/0x03/0x0B/0x0D/0x10 codes, .NET ReadLine parity, delete-after-ingestion, FirstErrorCode semantics, RunHeadless version/register/unregister/post-install exit chain) |
| 2 | `internal/ipc/coalescer.go` + `pipe_windows.go` + `pipe_other.go` named pipe server, forwarder, 150 ms coalescer | ✅ done + tested | real `\\.\pipe\FileConverterGoIPC` round-trip, ping, 12 concurrent senders, malformed-request rejection, ErrPrimaryNotRunning class; coalescer merge/case-sensitivity/absolute-cap/close-flush tests |
| 3 | `internal/shell/` HKCU/HKLM context-menu installer (`registry.go`, `verbs.go`, `entries.go`, `register.go`, `store_windows.go`, `store_other.go`) | ✅ done + tested | mem-store full Register/Sync/Unregister cycle incl. foreign-key survival, real-registry dry-run under `HKCU\Software\file-converter-go-tests\run-<rand>` with verified total cleanup (no residue found post-run), intersection-enable rule tests |
| 4 | `cmd/shell-launcher/main.go` (+ platform files) | ✅ done + tested | argv collection incl. `%N` literal filter, pipe fast path, temp-list naming `-N` parity, 7500-char threshold math |
| 5 | `assets/i18n/**` 28 catalogs + `_extract.py` + `README.md` | ✅ done + verified | neutral 161 keys → en 154 (7 dead pruned); 26 legacy resx extracted programmatically, `th.json` authored (154/154 coverage validated by re-running `_extract.py`); zero extra keys vs en; counts table in report |
| 6 | root `main.go` + `app.go` (+ `app_bound.go`, `app_upgrade.go`, `app_test.go`, `logger_wrap.go`, `console_windows.go`/`console_other.go`, `platform_windows.go`/`platform_other.go`) | ✅ done + tested | 27/27 bound methods verified by source scan (exact § 5.2 names); 7 events wired; auto-exit coordinator; upgrade probe (mapper for open issue #2 in `engineEmitter`); embed trio |
| 7 | `frontend/dist/keep.txt` placeholder | ✅ done | D subsequently shipped a real dist — placeholder remains harmlessly inside it |
| 8 | gates + live verification | ✅ done | see "Final gate block" |

## Gate results so far (all run from `file-converter-go/`)

```text
go build ./internal/ipc/... ./internal/shell/... ./cmd/shell-launcher/...   → exit 0
go vet   ./internal/ipc/... ./internal/shell/... ./cmd/shell-launcher/...   → exit 0
go test -count=1 ./internal/ipc/...                                          → ok (2.9 s, real named pipe tests)
go test -count=1 ./internal/shell/...                                        → ok (0.5 s, incl. real HKCU temp-root test)
go test -count=1 ./cmd/shell-launcher/...                                    → ok (0.5 s)
GOOS=linux cross-build of all three packages                                 → exit 0
```

### `-race` gate note (toolchain reality, not skipped lazily)

`go test -race` on windows/amd64 requires cgo (`go: -race requires cgo`), and this machine has NO
C compiler (`gcc` not found; AGENTS.md § 3.1 / CRUSH.md FM4 deliberately keep the project
CGO_ENABLED=0-compatible). The race binary therefore cannot exist here. Mitigations applied:
full `-count=1` suites with heavy concurrent tests (coalescer 8×25 racing Add, 12 parallel pipe
senders, per-connection goroutines with LockOSThread impersonation) all green, plus GOOS=linux
cross-build. Re-run `-race` on any CI box that ships gcc (Phase 3).

## Anti-slop self-scan

`TODO|FIXME|not implemented|... rest|omitted|etc.` over `internal/ipc/**`, `internal/shell/**`,
`cmd/shell-launcher/**`, `assets/i18n/**`: **0 hits** (final scan recorded at bottom after root).

## Decisions & deviations (Worker C)

1. **Locales() = 28 codes, not 27** — docs/00 § 9 prose says "27 shipped dictionaries" but the
   frozen `domain.Locales()` (internal/domain/events.go, transcribed verbatim from § 14) returns
   en + th + 26 legacy codes = 28. Blueprint rule "§ 4 code wins shape" → shipped 28 JSON files,
   one per frozen code. (ur kept as `ur`, NOT `ur-PK`: the frozen list says `ur`; README + report
   record the mis-named resx mapping honestly.)
2. **`--register/--unregister` missing value** now terminates with 0x0B/0x0D (docs/03 § 7 A2 fix)
   instead of legacy `break`-continue. **Unknown flag** exits 0x10 with the legacy verbatim text.
3. **Exit code chain**: exit = FIRST coded error (Debug.FirstErrorCode). Register/unregister
   reproduce Helpers.cs ordering: coded 0x05 logged BEFORE 0x0C/0x0E only for genuine registry
   write failures (marker `ipc.RegistryWriteMarker` implemented by `shell.WriteError`);
   precondition failures stay uncoded → 0x0C/0x0E.
4. **HKCU register needs no elevation** (registry-only verbs, no regasm) — conscious deviation;
   HKLM written only when `MachineAvailable()` (real HKLM handle opened with ALL_ACCESS = elevated).
5. **Directory/Drive cascades** get the `Extended` (Shift) keyword — legacy AllFiles COM
   association covered FILES only (extensionless selections failed CanShowMenu); this port adds
   folder/drive verbs as an opt-in improvement, never always-visible.
6. **Verb command**: `"<launcher>" --conversion-preset "<FullName>" "%1"` — extra selected files
   are appended by the shell and/or arrive as burst launches; the launcher forwards all of them,
   and the 150 ms coalescer merges bursts into ONE EnqueueBatch either way (docs/03 § 6.1). The
   >7500-char fallback to `file-converter-input-list[-N].txt` lives in the launcher; the primary
   ingests + deletes it (delete-after-ingestion deviation, documented in ipc package doc).
7. **Domain untouched** — `jobs:completed` payload fix (open issue #2) will be solved with a
   mapper struct at the App boundary in `app.go` (frozen `ConversionJobsTerminated` has no JSON
   tags; frontend expects `{allSucceed}`).
8. **InstallerAPI shape**: `Register/Unregister/IsAdmin/MenuEntries/Paths` implemented exactly as
   frozen; `RegisterContextMenu()/UnregisterContextMenu()` are the § 5.2 bound-method entrypoints
   (call Register/Unregister with the legacy extensionPath="" slot).
9. **`--version` prints `2.2`** — legacy .NET Version.ToString() omits a zero patch (docs/03
   § 2.1). `FullVersionString()` = "2.2.0" feeds AppInfoDTO.Version.
10. **Primary survives invalid forwarded batches**: a coalesced enqueue whose preset vanished
    between forward and flush logs coded 0x02 (or 0x04 with no settings) but does NOT shut the
    GUI down — legacy killed the whole process from AskForShutdown; here the window owns other
    batches (documented deviation in enqueueCoalesced comment).
11. **jobs:completed emitted ONCE**: internal/engine publishes it through Options.Emitter; the
    app-boundary `engineEmitter` adapter performs the open-issue-#2 payload mapping so the app
    never re-emits in onJobsTerminated (no duplicate events; poller disabled via NoBatchPoll).
12. **GetExtensionMatrix has no preset parameter in the frozen § 5.2 signature**, so `checked`
    answers are the false baseline per extension/category; Worker D overlays the draft preset's
    inputTypes client-side (its store already does exactly this per § 5.1).
13. **--version prints `2.2`** — legacy .NET Version.ToString() omits a zero patch (docs/03
    § 2.1). `FullVersionString()` = "2.2.0" feeds AppInfoDTO.Version. = `GetLocales()/SetLocale()` (the only two i18n names in § 5.2). The
    frontend imports catalogs via Vite from `assets/i18n` (docs/00 § 1); the Go side reads the
    embedded `localeFS` for countdown/UserState strings. No extra bound methods (keeps Worker D's
    § 5.4 shims 1:1 with § 5.2).

## Registry keys written by the installer (base = `Software` prod / test root otherwise)

Per root (HKCU always; HKLM additionally when elevated), per class C ∈ {`*`, `Directory`, `Drive`}:

- `HK<Root>\Software\Classes\<C>\shell\FileConverter` — `(Default)`="File Converter",
  `Icon`="<exe>,0", `Position`="Bottom"; `Extended`="" (Directory/Drive only)
- `...\shell\FileConverter\<Folder>[\<Folder>...]\(Default)` = folder name (+`Icon` when DisplayPresetIcons)
- `...\shell\FileConverter\...\<ShortName>\(Default)` = short name (+`Icon` when DisplayPresetIcons)
- `...\shell\FileConverter\...\<ShortName>\command\(Default)` = `"<launcher>" --conversion-preset "<FullName>" "%1"`
- `...\shell\FileConverter\ConfigurePresets` (+`command`) → `"<exe>" --settings`
- `HKCU\Software\FileConverter` → value `Path` = main exe (legacy MSI-replacement contract;
  read by shell-launcher + legacy extension). `DisplayPresetIcons` (REG_SZ, user-set) is READ
  (bool.TryParse parity) but NEVER written/deleted by this installer.

Uninstall deletes ONLY `Classes\<C>\shell\FileConverter` trees (+HKLM mirror if present), the
`Path` value when it equals this install's exe, and `Software\FileConverter` only when empty.

## Root wiring — ACTUAL signatures used (A/B landed mid-session; main.go compiles against them)

- `diagnostics.New(diagnostics.Options{})` → `*diagnostics.Logger` (implements domain.Logger)
- `config.New(config.Options{EmbeddedDefaultSettings, Log, LogError})` → `*config.Store` (domain.StoreAPI)
- `pathutil.New()` → `*pathutil.Engine` (domain.TemplateAPI)
- `clipboard.New()` → `*clipboard.Clip` (domain.ClipboardAPI)
- `converter.NewRegistry(converter.RegistryOptions{Template, Logger, HwAccel})` → engine.ConverterSource
- `engine.New(engine.Options{Settings, Template, Converters, Emitter, Clipboard, Logger, ArchiveFolderName})` → domain.ServiceAPI
- `converter.Resolve(tool string) (path, source string, err error)` — frozen § 7.6, wired as AppDeps.Middleware
- `shell.NewInstaller(domain.ShellPaths{Executable, Launcher, RegistryKeyName})` → (*shell.Installer, error)

Extra exports on *App beyond the frozen 27 (Wails will bind them in Phase-3 regeneration; all
same-package lifecycle helpers): `SetCommandLine`, `Wire`, `Log`, `FinalExitCode`, `T`,
`OnSecondInstanceLaunch` (the § 8.1 name itself).

Event routing decisions: `internal/engine` publishes `jobs:batch-updated` / `queue:summary` /
`jobs:completed` itself through `engine.Options.Emitter`; main.go's `engineEmitter` adapter maps
`domain.ConversionJobsTerminated` → `jobsCompletedPayload{allSucceed}` (open issue #2 fixed AT
the app boundary, domain untouched) and routes to `runtime.EventsEmit`. AppDeps.NoBatchPoll=true
disables the ServiceAPI-poll fallback so no event is ever doubled; `OnTerminated` still drives
the auto-exit coordinator.

Live binary verification (this machine, 2026-11-28):
- `build/bin/file-converter-go.exe --version` → stdout banner + "2.2", exit 0, no window.
- `--bogus-flag` → exit 16 (0x10), legacy text on stderr.
- `--register-shell-extension <exe>` → 36 preset verbs + ConfigurePresets built from the REAL
  user Settings.user.xml; `HKCU\Software\FileConverter\Path` written ABSOLUTE (Unicode path
  survived); `--unregister-shell-extension` → every key removed, empty app key pruned, unrelated
  classes (`.png`) untouched.
- PE header check: both exes SUBSYSTEM=2 (GUI) → zero console flash by construction.

## Root wiring assumptions (historical, superseded above)

## Resume instructions

1. Run the four package gates above; all must still pass.
2. Continue deliverable 6 (root `main.go`/`app.go`): see Deliverable tracker.
3. Create `frontend/dist/keep.txt` placeholder (D owns dist; keep.txt may be replaced).
4. `go vet .` at root is EXPECTED to fail only with "package github.com/apkgap/file-converter-go/internal/{config,pathutil,diagnostics,clipboard,engine,converter} ... not found"-class errors until A/B land. Record actual output below when done.

## Final gate block (2026-11-28, from `file-converter-go/`)

```text
go build ./internal/ipc/... ./internal/shell/... ./cmd/shell-launcher/...      → exit 0
go build .                                                                     → exit 0  (FULL ROOT GREEN — A/B landed)
go build ./...                                                                 → exit 0  (whole module)
go vet ./internal/ipc/... ./internal/shell/... ./cmd/shell-launcher/... .      → exit 0
go vet ./...                                                                   → exit 0  (whole module)
go test -count=1 ./internal/ipc/...                                            → ok 2.9 s (real named-pipe suite)
go test -count=1 ./internal/shell/...                                          → ok 0.5 s (mem + real-HKCU temp root)
go test -count=1 ./cmd/shell-launcher/...                                      → ok 0.4 s
go test -count=1 .                                                             → ok 0.8 s (root boundary)
go test -race -count=1 ./internal/ipc/... ./internal/shell/...                  → IMPOSSIBLE HERE:
    -race on windows requires cgo; no gcc on PATH (CGO_ENABLED=1 attempt fails at
    runtime/cgo build). Mitigated with concurrency-heavy -count=1 tests (see gate note above).
GOOS=linux go build (ipc, shell, shell-launcher)                               → exit 0
gofmt -l (Worker C files only)                                                 → 0 files
anti-slop scan TODO|FIXME|not implemented|... rest|omitted for brevity|etc.    → 0 hits (only this
    BUILDLOG's own quoted pattern mentions them)
git -C FileConverter status --short                                            → empty
go build -trimpath -ldflags "-s -w -H windowsgui" -o build/bin/file-converter-go.exe .   → 9.7 MB GUI exe
go build -trimpath -ldflags "-s -w -H windowsgui" -o build/bin/shell-launcher.exe ./cmd/shell-launcher → 3.2 MB GUI exe
```
