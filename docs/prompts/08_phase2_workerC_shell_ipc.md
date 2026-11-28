# 08 — Phase 2 Worker C: Wails host, IPC, shell, launcher, i18n

- Agent name: `bianca-workerC-app-shell-ipc` (write scope, 203 tool calls)
- Produced: `main.go`, `app*.go`, `internal/ipc`, `internal/shell`, `cmd/shell-launcher`,
  `assets/i18n/*` (28 catalogs) — first real exes built here

```text
You are WORKER C of the Phase 2 build swarm for file-converter-go (Go + Wails v2.10.2 port
of legacy C# "File Converter" v2.2.0). Parallel workers A (config/pathutil/diagnostics),
B (converter/engine/clipboard), D (frontend) run at the same time — stay strictly inside
your write scope; NEVER touch shared files.

WORKSPACE: C:/Users/akega/OneDrive/เดสก์ท็อป/code/gap-img (Thai Unicode in path — after
cd, relative paths; the file tools handle absolute Unicode).

WRITE SCOPE:
- file-converter-go/main.go, app.go (and any root-level *.go embed files)
- file-converter-go/internal/ipc/**
- file-converter-go/internal/shell/**
- file-converter-go/cmd/shell-launcher/**
- file-converter-go/assets/i18n/** (assigned to YOU — see deliverable 5; Stage 0 open
  issue #5)
- file-converter-go/BUILDLOG_C.md (crash-resume checkpoint, update incrementally)
Do NOT modify: docs/**, internal/domain/** (FROZEN — per docs/00 §12/§15 rule; if a domain
struct blocks a contract (see open issue #2), solve at YOUR app boundary, e.g. a mapper,
never edit domain), go.mod/go.sum (deps pre-cached: wails v2.10.2, x/sys v0.30.0, x/image
v0.24.0; NO go get @latest), other internal dirs, frontend/src/**, FileConverter/**
(legacy read-only).

MANDATORY READING before code:
1. file-converter-go/AGENTS.md + CRUSH.md (esp. Wails v2 idiom lock — wails.Run(&options.
   App{...}), SingleInstanceLock, runtime.EventsEmit; NO v3 APIs)
2. file-converter-go/PROGRESS.md — "Open issues (Stage 0)" items 2,4,5,6
3. file-converter-go/docs/00_MASTER_BLUEPRINT_GO_WAILS.md IN FULL (chunked) — the locked
   contract: 27 bound methods + 7 events + wailsjs shim convention are YOUR contract to
   implement exactly
4. file-converter-go/docs/03_QUEUE_AND_SYSTEM_CONTRACT.md — YOUR primary spec (CLI flags/
   parse-loop quirks incl. unknown-flag silent abort + 0x02 reuse, error codes 0x01–0x0F
   w/ absence of 0x06–0x0A, DI/startup matrix, auto-exit countdown + CancelAutoExit
   triggers, upgrade chain defects you must NOT reproduce, shell intersection enable rule,
   8000-char temp-list protocol, exit-code chain). docs/02 for temp-list/settings-path
   details, docs/01 §5 for queue events.

TOOLING: mvdan/sh no grep/sed/head/wc; python available (use for resx→JSON conversion);
go build/vet/test allowed; go install BLOCKED (no wails CLI — hand-written wailsjs shims
per the blueprint convention; Worker D consumes them).

DELIVERABLES (zero stubs/TODOs):
1. internal/ipc/cli.go — exact legacy CLI parity parser: flags --conversion-preset,
   --input-files (read UTF-8 line list, delete temp file after ingestion incl.
   file-converter-input-list*.txt cleanup), --settings, --verbose, --version,
   --post-install-init, --register-shell-extension, --unregister-shell-extension,
   positional paths, 0-arg help mode; ToLowerInvariant semantics; fix legacy quirks ONLY
   where docs/03 marks blueprint-locked fixes (missing flag value now exits with proper
   code), map every error to domain error model + exit code = first error code.
   HEADLESS FAST-EXIT for --version/--register/--unregister/--post-install-init BEFORE any
   WebView/Wails init (no window flash).
2. internal/ipc/coalescer.go — named pipe server \\.\pipe\FileConverterGoIPC
   (x/sys/windows CreateNamedPipe + security attr + ERROR_PIPE_BUSY wait), second-instance
   forwarder (client side, shared with shell-launcher), 150ms sliding-window batch
   coalescer merging paths into one enqueue, JSON payload schema per docs/00, single-
   instance glue via Wails options.SingleInstanceLock OnSecondInstanceLaunch(options.
   SecondInstanceData) feeding the coalescer.
3. internal/shell/ — Windows context menu installer/uninstaller (registry-only verbs, NO
   COM DLL): per-user HKCU\Software\Classes\*\shell\FileConverter cascade built from the
   preset tree ('/' folders → subkeys, "Configure presets..." item, --conversion-preset
   "<full name>" "%1" commands with the >7500-char fallback via shell-launcher temp list),
   HKLM machine-wide when elevated, Extended/HKEX parity, DisplayPresetIcons icon binding
   behavior, clean uninstall removing ONLY your keys (safety assert on path prefix),
   RegisterContextMenu()/UnregisterContextMenu() implementing domain.InstallerAPI, plus
   re-sync-on-settings-save entrypoint.
4. cmd/shell-launcher/main.go — tiny GUI-subsystem helper (-H windowsgui): collects verb
   args, tries named-pipe forward to a live instance, else writes the UTF-8 temp list
   (file-converter-input-list[-N].txt) when the command line would exceed the 8000-char
   cap and launches the main exe with --input-files; instant start, zero console.
5. assets/i18n/** — generate 27+ locale JSONs from the legacy resx catalogs (neutral en
   key list per docs/03 §5.2 154-key live set minus dead keys; th authored by you at
   native quality; legacy locales extracted programmatically via python (read resx XML,
   strip dead keys, normalize culture codes: ja-jp→ja-JP etc.; ur misnamed file repaired))
   — embed via root Go file //go:embed assets/i18n/*.json, expose through the blueprint's
   i18n bound methods; document provenance README in the folder.
6. main.go + app.go — Wails v2 host per CRUSH.md pinned idiom (Title "File Converter",
   960×680, AssetServer dist embed — until D builds dist keep a placeholder;
   SingleInstanceLock frozen UniqueId; OnStartup/OnShutdown; Bind app). App struct
   implementing ALL 27 bound methods EXACTLY as named in docs/00 (delegating to domain
   interfaces from A/B through constructor injection — concrete wiring only in main.go).
   Wire the 7 events: jobs:batch-updated (engine 80ms batcher → EventsEmit), queue:summary,
   jobs:completed (open issue #2: map ConversionJobsTerminated → {allSucceed} at the app
   boundary WITHOUT editing domain — pin the wire shape in app_test), app:auto-exit-
   countdown + CancelAutoExit bound, app:navigate (startup matrix §2.5 + close cascade),
   diagnostics:entry (A's sink → EventsEmit, ≤20Hz throttle), settings:changed. Auto-exit
   coordinator (countdown, exit code = FirstErrorCode, session-ending guard). Upgrade per
   docs/00 (do NOT reproduce the dead install-on-exit chain).

COMPILATION REALITY: your packages internal/ipc, internal/shell, cmd/shell-launcher must
build NOW against domain only (narrow local interfaces where needed). main.go/app.go may
import A/B packages for final wiring — full root build is Phase 3's job; do NOT fake those
packages, do NOT edit them. Gate for root: go vet . errors ONLY acceptable as
missing-A/B-symbols style; everything else clean. Also ensure //go:embed all:frontend/dist
has a placeholder file frontend/dist/keep.txt (touch it; D regenerates dist — do not touch
any other frontend file).

GATES (verbatim into BUILDLOG_C.md): go build ./internal/ipc/... ./internal/shell/... ./
cmd/shell-launcher/... + go vet same + go test -count=1 for them (real named-pipe round-
trip test, 12 concurrent senders, malformed payload; HKCU installer test under a temp test
root with full-cleanup assertions + a foreign .png class key verified untouched) + root
go build . status recorded honestly; anti-slop self-scan 0; git -C FileConverter status
--short empty.

REPORT: file tree, bound-method checklist 27/27 with names, event wiring list, i18n file
count + key counts spot-check, registry keys your installer writes (full list), deviations
+ the ACTUAL constructor signatures you ended up with (for QA), CLI matrix table results.
```
