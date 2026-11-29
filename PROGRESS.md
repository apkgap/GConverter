# PROGRESS — Swarm Pipeline State (crash-resume checkpoint)

> Machine may crash (GPU instability). This file lets any new agent session resume WITHOUT re-reading legacy C# or re-dispatching finished work.
> Last updated: 2026-11-29 (perf) — **PERF A/B + B1/B2 DONE**: real same-machine A/B vs the installed
> ORIGINAL FileConverter.exe (550-file Thai-named datasets, byte-identical ffmpeg) → `docs/PERF_AB_REPORT.md`;
> batch-fan + buffer pool + GC boost + BestSpeed staging landed (To Webp equal-pool 0.39× → 1.67× the
> original; outputs byte-identical, 3-way SHA proof). Two latent defects fixed: C-1 shared Registry.xml
> wrote RFC3339 where the legacy needs FILETIME (this had BLOCKED the installed original app's conversions
> until repaired — backup at %TEMP%\Registry.xml.*), C-2 the pool setting was ignored (historical
> "pool=2" measurements ran pool≈NumCPU/2 — see QA report "Perf addendum" P1). Gates all green incl.
> -race ×2 + 550-stress. Harness `tests/perf/` (FC_AB=1-gated), runner `scripts/ab-bench.ps1`, pre-session
> exe kept at `build/ab-pre/gconverter.exe` as the A/B baseline. Prior state (rebrand):
> Last updated: 2026-11-28 (rebrand) — **REBRAND DONE: the program is GConverter** (display "GConverter",
> folder stays `file-converter-go/`). Module → `github.com/apkgap/gconverter`; binaries → `gconverter.exe` /
> `gconverter-launcher.exe`; menu tree → `shell\GConverter`; app keys → `HKCU\Software\GConverter`;
> pipe → `\\.\pipe\GConverterIPC`; UniqueId prefix → `GConverter-`; temp prefix → `gconverter-input-list`;
> banner → `GConverter v2.2 (64 bits)`. Settings FILES stay `%LOCALAPPDATA%\FileConverter\*` + archive
> default `Conversion Archives` (XML-v4 data-compat contract — deliberately unchanged). The
> registry-separation defect is FIXED (un-register now also courtesy-cleans OUR old `shell\FileConverter`
> trees, never legacy-referencing keys) and the machine's legacy `Software\FileConverter` `Path` was
> restored to `C:\Program Files\File Converter\FileConverter.exe`. All gates green (module build/vet/test,
> `-race` on changed pkgs, 550 stress, live register/unregister E2E) — `docs/QA_RELEASE_REPORT.md`
> § "Rebrand: GConverter (addendum)" (R1–R6, new SHAs). See NAME MAPPING below before touching any
> naming. Prior state (behaviour unchanged): earlier line: **PIPELINE COMPLETE + RACE SWEEP DONE GREEN** — Phase 2
> (Stage 0 + Workers A–D) and Phase 3 (QA + release) are DONE; the post-first-release `-race` sweep
> (portable gcc now installed) found 3 data races (R1 chained-job mirror / R2 ffmpeg parser / R3 engine
> live-slot merge), all fixed at root cause with zero domain edits, full `-race -count=1`/`-count=3`
> sweeps green, binaries rebuilt (report addendum A3–A5). Phase-3 artifacts: `docs/QA_RELEASE_REPORT.md`
> (gates G1–G7 + race-sweep addendum, 550-file stress metrics, fixed defects D-1…D-7), `tests/stress/`
> (2A/2B/2C/2D/G6 harness), `scripts/` (run-stress-500.ps1, Install/Uninstall-ContextMenu.bat), final
> binaries in `build/bin/` (file-converter-go.exe 13,196,288 B · shell-launcher.exe 3,257,856 B —
> SHAs in addendum A3/Gate 4, supersede the § 12 table).
> ⚠️ CRITICAL BUILD FACT discovered in Phase 3 (report D-1): manual `go build` of the root GUI
> binary REQUIRES `-tags production`; without a wails build tag the linker picks the stub frontend
> and the exe silently no-ops (MessageBox + exit 0, NO window, NO conversions). All future builds
> and CI scripts MUST use the command in "Phase 3 gate commands" below.
> Phase 1.5 artifacts remain: `docs/00_MASTER_BLUEPRINT_GO_WAILS.md` (2,255 lines)
> + `docs/AUDIT_REPORT.md`; docs/01–03 force-fixed (22 defects, 0 open).

## Name mapping (REBRAND — authoritative, 2026-11-28)

| Surface | Old | New |
|---|---|---|
| Go module | `github.com/apkgap/file-converter-go` | `github.com/apkgap/gconverter` |
| Main exe | `build/bin/file-converter-go.exe` | `build/bin/gconverter.exe` |
| Launcher exe | `build/bin/shell-launcher.exe` | `build/bin/gconverter-launcher.exe` |
| Context-menu tree | `HKCU\Software\Classes\<class>\shell\FileConverter` (label "File Converter") | `…\shell\GConverter` (label "GConverter") |
| App registry keys | `HKCU\Software\FileConverter` (`Path`, `DisplayPresetIcons`) | `HKCU\Software\GConverter` (legacy key now READ-ONLY fallback in the launcher; never written/deleted) |
| Named pipe | `\\.\pipe\FileConverterGoIPC` | `\\.\pipe\GConverterIPC` |
| SingleInstanceLock id | `FileConverterGo-AF9B72B5-F4E4-44B0-A3D9-B55B748EFE90` | `GConverter-AF9B72B5-F4E4-44B0-A3D9-B55B748EFE90` |
| Temp input-list prefix (writer) | `file-converter-input-list[-N].txt` | `gconverter-input-list[-N].txt` (reader accepts any path) |
| Window title / `<title>` / banner | "File Converter" / `File Converter v2.2 (64 bits)` | "GConverter" / `GConverter v2.2 (64 bits)` |
| Settings files | `%LOCALAPPDATA%\FileConverter\Settings.user.xml` + `Registry.xml` | **UNCHANGED** (docs/00 XML-v4 data-compat contract) |
| Archive folder default | `Conversion Archives` | **UNCHANGED** (data-compat) |
| CLI flags / exit codes / bound methods / events / wire shapes | — | **UNCHANGED** (parity surface) |

## Pipeline map

| Phase | Gate | Status |
|---|---|---|
| Phase 1 — reverse-engineer specs | docs/01, docs/02, docs/03 | ✅ DONE + verified (lazy-token scan clean, FileConverter/ git status clean) |
| Phase 1.5 — audit + blueprint | docs/00_MASTER_BLUEPRINT_GO_WAILS.md + docs/AUDIT_REPORT.md | ✅ **DONE** — AUDIT (8 Check-B items + 20 Phase-1 findings verified line-by-line; bundled `ffmpeg.exe` 8.0.1 + `gswin64c.exe` 10.02.1 probed empirically; Wails v2.10.2 API read from the module cache), FORCE-FIX (22 defects: 6 CRITICAL / 10 MAJOR / 6 MINOR, all repaired in place; docs/01 → 1,400 lines, docs/02 → 536, docs/03 → 818), REDUCE (`docs/00_MASTER_BLUEPRINT_GO_WAILS.md` 2,255 lines + `docs/AUDIT_REPORT.md`). Final token sweep over all five docs: 0 residual hidden-content hits; `git -C FileConverter status --short` empty |
| Phase 2 Stage 0 — foundation lock | go.mod, wails.json, assets/, internal/domain, frontend scaffold | ✅ **DONE** — gates (all from `file-converter-go/`): `go build ./internal/domain/...` exit 0; `go vet ./internal/domain/...` exit 0; `go mod tidy` leaves domain green, `go.sum` = 7,294 B (requires wails v2.10.2, golang.org/x/sys v0.30.0, golang.org/x/image v0.24.0; go directive normalized to `1.22.0`); `cd frontend && npm install --no-audit --no-fund` = 137 pkgs, `npx tsc --noEmit` exit 0; `assets/Settings.default.xml` SHA-256 == legacy (97,832 B, 76 `<ConversionPreset>`, SerializationVersion="4"); `build/windows/icon.ico` SHA-256 == `FileConverter/Resources/Icons/ApplicationIcon.ico` (120,605 B); `git -C FileConverter status --short` empty |
| Phase 2 Stage 1 — Workers A–D (parallel, non-overlapping) | internal packages + app + frontend | ✅ **DONE** — A (config/pathutil/diagnostics), B (converter/engine/clipboard, real ffmpeg+gs smoke), C (ipc/shell/main+app+cmd/i18n 28 catalogs), D (frontend React, 27/27 + 7/7, dist 628,972 B). Full-module `go build ./...` + `go vet ./...` green; per-worker BUILDLOG_A/B/C/D.md |
| Phase 3 — QA gates + 500-file stress + exe | docs/QA_RELEASE_REPORT.md | ✅ **DONE** — G1 (vet/build/`go test -count=3 ./...` all 12 pkgs, anti-slop clean), G2 (27↔27 bound + 6 documented lifecycle extras, 7/7 events, open issues #1/#2 verified at wire level, tsc+vite green, exe rebuilt vs fresh dist), G3 (headless codes 0/16/11/3, PE SUBSYSTEM=2, --settings window+programmatic close), G4 (**2A To Webp 550/550 @13.6 img/s 40.4 s 727 MB peak 100% integrity**; Scale25 550/550 @53.8; Rotate-right 550/550 @45.1; **2B storm 550/550 zero collisions single-primary**), G5 (2C cancel children dead 541 ms / 2D _TEMP+archive 50/50 clean), G6 (HKCU register→right-click-sim→unregister, .png byte-identical), G7 (final `-tags production` builds, `build/bin` only). Fixed 7 defects D-1…D-7 at root cause (see report § 10); **-race toolchain-impossible** (no gcc / CGO_ENABLED=0) → compensated with -count=3 + GOMAXPROCS/CPU-load flake battery, re-run on gcc CI. `git -C FileConverter status --short` empty |
| Post-release hardening — race sweep & concurrency fixes | docs/QA_RELEASE_REPORT.md “Addendum: Race sweep & concurrency fixes (post-first-release)” | ✅ **race sweep DONE green** — first-ever `go test -race` (per-command `CGO_ENABLED=1` + w64devkit gcc 16.2.0, production invariant CGO_ENABLED=0 kept) surfaced 19 trace blocks = 3 root causes: **R1** chained-job State race between Convert and the 40 ms mirror goroutine (gif.go:141↔:181) → mutex-guarded chained-state helpers in gif/office/cda; **R2** `ffmpegOutputParser` shared by both `RunHidden` scan goroutines (ffmpeg_progress.go:65↔:132) → parser-internal mutex + `failure()` accessor; **R3** `syncProgress`→`job.CurrentOutputIndex` vs lock-free `OutputPath()` reads during Convert (queue.go:424↔dto.go:122-128) + unlocked `prepareJob` mutations → engine-local `liveSlot` map, snapshot-publish prepare, **0 domain edits**; bonus: cancel partial-output survivor race (2C) closed via cleanup ownership split. Gates 1–6: vet(cgo) 0 · `-race -count=1` + `-count=3` full sweeps **all pkgs ok, 0 warnings** · CGO_ENABLED=0 build/vet/test 0 · rebuilt exes (main **13,196,288 B** sha `4297577c…377fe`, launcher byte-identical `ca27d699…f953`) · --version 0/“2.2”, --bogus-flag 16, both SUBSYSTEM=2 · 550-file stress 6/6 PASS (To Webp 12.35 img/s, 2C ×5 battery clean) · legacy `FileConverter/` git-clean |
| Rebrand — GConverter + registry separation | docs/QA_RELEASE_REPORT.md § "Rebrand: GConverter (addendum)" (R1–R6) + NAME MAPPING above | ✅ **REBRAND DONE** — module `github.com/apkgap/gconverter` (76 import sites, 54 files, go 1.22.0 + pinned deps byte-kept); binaries `gconverter.exe` 13,193,728 B sha `5dca3f1a…29c4ca` / `gconverter-launcher.exe` 3,259,392 B sha `09b289b2…55a582f` (old exes deleted; `-tags production` + `-H windowsgui` verified, SUBSYSTEM=2, --version rc0 / --bogus-flag rc16); menu tree `shell\GConverter` + app keys `HKCU\Software\GConverter` (Path+DisplayPresetIcons writers/readers moved; legacy key read-only fallback in the launcher, NEVER written/deleted — store guard + tests); un-register courtesy removes only OUR old trees (foreign/mixed/COM/shellex survive — targeted memStore tests + planted-tree assertions in the isolated real-registry test); settings files + archive name unchanged (contract decision documented in R2.3); pipe/UniqueId/temp-prefix/banner/title/i18n (240 catalog replacements in 25 JSONs + 11 catalog.ts values, keys untouched) rebranded; gates: CGO0 build/vet/test RC=0 all 12 pkgs, `-race` shell+ipc+root 0 races (gcc 16.2.0), FC_QA_STRESS full 550 suite ok 181.2 s incl. G6 lifecycle, live E2E via winreg: old trees gone (unregister rc0), new trees 3×161 subkeys label "GConverter", `Software\GConverter` Path = `build\bin\gconverter-launcher.exe`, legacy `Software\FileConverter` Path RESTORED to `C:\Program Files\File Converter\FileConverter.exe`; legacy `FileConverter/` untouched |

## How to resume after a crash

1. Check `file-converter-go/docs/` on disk:
   - If `00_MASTER_BLUEPRINT_GO_WAILS.md` + `AUDIT_REPORT.md` exist and docs/01–03 look final → Phase 1.5 is DONE, skip to Stage 0.
   - If missing/partial → verify bjorn's outputs (see checklist below), then either (a) re-dispatch Phase 1.5 auditor with `access=write` using the original brief in `file-converter-go/prompts/02_PHASE1_5_AUDIT_REDUCE.md` (adapted doc filenames below), or (b) if docs/00 is already complete and self-consistent, accept it and run the checklist yourself.
2. Run the Phase 1 completion criteria every time (cheap, no full reads):
   - Lazy-token scan over `file-converter-go/docs/*.md` (Grep tool): `TODO|FIXME|TBD|omitted for brevity|similar to above|etc\.` → must be 0 hits.
   - `git -C FileConverter status --short` → must be empty (legacy is read-only ground truth).
   - Count `<ConversionPreset ` in `FileConverter/Application/FileConverter/Settings.default.xml` == catalog rows in docs/02 (76).
3. Phase 2 dispatch order is STRICTLY sequential at Stage 0 → then parallel Workers A–D. Workers must compile against `internal/domain` ONLY (no cross-worker package deps). Their full briefs = `prompts/03_PHASE2_BUILD_SWARM.md` with the write-scope table in `CRUSH.md` §3.

## Phase 2 write scopes (non-overlapping, safe to run 4 in parallel)

- **Stage 0 (coordinator, alone first)**: `go.mod` (module github.com/apkgap/file-converter-go, go 1.22), `wails.json`, `assets/Settings.default.xml` (copy from `../FileConverter/Application/FileConverter/Settings.default.xml`), `build/windows/icon.ico` (from `../FileConverter/Resources/Icons/`), `internal/domain/*.go` (ALL shared types+interfaces, verbatim from docs/00), `frontend/` scaffold (package.json pinned: React 18, Vite 5, TS strict, Tailwind 3, zustand, @tanstack/react-virtual, lucide-react; tsconfig strict:true), `frontend/src/types/domain.ts` mirror. **Gate: `go build ./internal/domain/...` must pass before fanning out.**
- **Worker A**: `internal/config/**`, `internal/pathutil/**`, `internal/diagnostics/**` + their `*_test.go`. Specs: docs/00, docs/02.
- **Worker B**: `internal/converter/**`, `internal/engine/**`, `internal/clipboard/**` + tests. Specs: docs/00, docs/01.
- **Worker C**: `main.go`, `app.go`, `internal/ipc/**`, `internal/shell/**`, `cmd/shell-launcher/**` + tests. Specs: docs/00, docs/03.
- **Worker D**: `frontend/**` only. Specs: docs/00, docs/03.

## Phase 3 gate commands (FINAL — corrected this phase; use these verbatim)

- `go vet ./...` && `go build ./...` && `go test -count=1 ./...` — full module (`-count=3` for the
  release sweep, as done in Phase 3).
- `-race` is toolchain-impossible on this machine (no gcc + CGO_ENABLED=0 rule):
  `go: -race requires cgo` / `cgo: C compiler "gcc" not found`. Re-run `-race` on a CI box with gcc;
  meanwhile keep the GOMAXPROCS/CPU-load concurrency batteries.
  **SUPERSEDED (post-release hardening):** portable gcc 16.2.0 now lives at
  `C:/Users/akega/tools/w64devkit/bin` (NOT on PATH by design). Race sweeps run as
  `export CGO_ENABLED=1; export PATH="$PATH;C:/Users/akega/tools/w64devkit/bin"; go test -race -count=1 ./...`
  — note mvdan/sh needs the Windows `;` PATH separator. Full results: QA report addendum (all green).
- `cd frontend && npm install --no-audit --no-fund && npx tsc --noEmit && npm run build` (allow ~2–5 min npm).
- Manual wails-equivalent binary build (CLI unavailable, `go install` is permission-blocked): ensure
  `frontend/dist` exists, then — **`-tags production` is REQUIRED** (without any wails build tag the
  exe links the stub frontend: MessageBox "Wails applications will not build without the correct
  build tags", `wails.Run` returns nil, exit 0, zero GUI work — QA report D-1):
  `go build -trimpath -tags production -buildvcs=false -ldflags "-s -w -H windowsgui" -o build/bin/gconverter.exe .`
  `go build -trimpath -buildvcs=false -ldflags "-s -w -H windowsgui" -o build/bin/gconverter-launcher.exe ./cmd/shell-launcher`
  (shell-launcher needs no wails tag.) Build output lives ONLY in `build/bin/`.
  **REBRAND NOTE (2026-11-28):** the output names above are the current ones — the pre-rebrand
  `file-converter-go.exe` / `shell-launcher.exe` outputs are superseded and were deleted from
  `build/bin/`.
- Middleware: resolved at runtime per docs/00 § 7.6 — exe-dir → ancestor `FileConverter/Middleware`
  walk-up (Phase-3 D-2) → `FILE_CONVERTER_GO_MIDDLEWARE` → PATH (gs only). Never embed binaries.
- Stress: `FC_QA_STRESS=1 go test -timeout=90m -v ./tests/stress/` (or `scripts/run-stress-500.ps1`);
  550-file 2A via the real exe `--conversion-preset "To Webp" --input-files list.txt` with
  Thai-Unicode dirs; 2B/2C/2D/G6 in the same package; `FC_QA_COUNT=N` for a smoke subset.
- Context menu: `scripts/Install-ContextMenu.bat` / `scripts/Uninstall-ContextMenu.bat` (HKCU only).
- Note: `//go:embed all:frontend/dist` lives in root `main.go` (NOT assets/assets.go — see open
  issue #10; the earlier PROGRESS wording was superseded).

## Environment facts (verified this session)

- OS: Windows. Shell for agents: mvdan/sh — NO grep/sed/head/wc/pwsh/basename on PATH; `powershell.exe` exists; `python` exists. Use Read/Write/Edit/Grep/Glob tools (Unicode-safe).
- Go 1.27.4 (`C:\Program Files\Go\bin`), Node v24.16.0, npm 11.13.0, git 2.54.
- Network OK for Go module proxy (`go mod download github.com/wailsapp/wails/v2@v2.10.2` succeeded, cached at `C:/Users/akega/go/pkg/mod`).
- PERMISSION: `go install` blocked (yolo dangerous-commands list) — do NOT retry; `go build/vet/test/mod download` are allowed. `wails` CLI therefore NOT installed; use manual build path above.
- Workspace path contains Thai Unicode (`เดสก์ท็อป`) and lives under OneDrive — always relative paths, never hardcode absolute.
- Repos: root = NOT a repo; `FileConverter/` = repo (origin apkgap, upstream Tichau) — READ-ONLY; `file-converter-go/` = repo, branch `main`, ZERO commits, no remote.

## Known defects in the original briefs (already corrected in Phase 1 docs — trust the docs, not the prompts)

- `IsExternalPreset` does not exist in v2.2.0; `ConversionJobsTerminatedEventArgs` has no output-path list (only `AllConversionsSucceed`); no CancelAll/Esc cancel; ICO job = PO2-256 PNG → ffmpeg ICO muxer (no own size matrix); CD gate is flag-aggregation not a Mutex; the two PathHelpers.cs are DIFFERENT tools (app=template engine, extension=path/registry resolver); `DisplayPresetIcons` registry value has no writer in repo; upgrade install-on-exit chain is dead code (null-out bug, UpgradeService.cs:244); 0x02 error code reused; Avif/Ico/Pdf have no settings templates; Mp4 reuses Mkv template, Webp reuses Jpg; `FileConverter.ur.resx` mis-named (satellite culture broken); prompts/02 §Check-1 filename references are stale (actual: 01_COMPRESSION_ENGINE, 02_PRESETS_AND_FILES, 03_QUEUE_AND_SYSTEM_CONTRACT).

## Open issues (Stage 0) — blueprint contradictions & under-specified points found while transcribing verbatim

> **CLOSED (Phase 3)** — every item below was resolved during Phase 2/3; final wire-level
> verification of #1 (`inputCategory`) and #2 (`{allSucceed}` via the app-boundary mapper,
> `app_test.go` pinned) plus the empirical resolutions for #3–#11 are recorded in
> `docs/QA_RELEASE_REPORT.md` § 5 and the four BUILDLOGs. The text stays for provenance.

Recorded here instead of editing docs/00 (spec is the frozen contract). Workers: resolve at
integration; a docs/00 revision should then re-bless the affected lines.

1. **JobDTO category field name** — docs/00 § 2.8 Go tag is `json:"inputCategory"`, but the normative TS mirror in § 5.1 says `category`. Both were transcribed verbatim (`internal/domain/dto.go` vs `frontend/src/types/domain.ts`). Real wire key from Go = `inputCategory`; Worker D must not expect `category`.
2. **`jobs:completed` payload casing** — § 5.3 freezes `{ allSucceed: boolean }`, but § 4's `ConversionJobsTerminated` has no JSON tags, so Wails would emit `AllConversionsSucceed`. Worker C: add `json:"allSucceed"` via a NEW domain file or map at the App boundary (blueprint § 12/§ 15 escape hatch: new file, never edit frozen ones).
3. **encoding/xml cannot (un)marshal `Preset.Settings` (`map[string]string` with `xml:"Settings"`)** nor the legacy attribute form `<Settings Key="X" Value="Y"/>`, and `xml.Marshal(&Preset{})` alone emits `<Preset>` not `<ConversionPreset>`. Worker A must supply custom MarshalXML/UnmarshalXML (new file inside `internal/domain`, e.g. `xmlhook.go`, per docs/00 § 15 rule) or wrapper structs in `internal/config`. `Settings`-rooted documents work with the frozen tags as-is.
4. **go directive** — `go get`/`tidy` normalize `go 1.22` to `go 1.22.0` because wails v2.10.2 declares `go 1.22.0`. Semantically identical to the blueprint's `go 1.22`.
5. **Dependency pinning** — `tools/deps.go` (`//go:build tools`, never compiled) pins wails + x/sys + x/image so `go mod tidy` keeps `go.mod`/`go.sum` complete before Worker packages exist; without it tidy prunes everything (domain imports stdlib only). x/sys resolves to v0.30.0 (MVS floor from wails v2.10.2); ≥v0.34 would force the go line to ≥1.23/1.24. `go get golang.org/x/sys@latest` inside a worker would silently break the `go 1.22` rule — do not run bare `go get <dep>` upgrades.
6. **enum comments `// 7 … 25`** in `enums.go` are legacy C# source line numbers, NOT iota values (iota runs 0..17).
7. **`formatGoDuration`** — doc comment promises `mm:ss` for sub-hour spans, code (verbatim) prints `0:mm:ss`; legacy `TimeSpan.ToString("g")` is `0:mm:ss`. Comment is imprecise, behaviour correct — kept verbatim.
8. **`NewPreset(shortName, OutputNone)`** seeds `DefaultSettings(OutputNone)` → nil map (legacy threw). Callers must handle nil (docs/00 § 2.6 "caller turns nil into ErrMissingDefaultSettings"). No guard exists in domain by design.
9. **assets/i18n/** — the 27 JSON locale catalogs are listed in docs/00 § 1 but unassigned in § 15 and NOT created in Stage 0 (out of coordinator scope). Root `main.go`'s `//go:embed assets/i18n/*.json` (Worker C, docs/00 § 8) will not compile until they exist — schedule before or inside Worker C's brief.
10. **frontend/dist embed** — docs/00 § 8 forbids putting `//go:embed all:frontend/dist` in `assets/assets.go` (unreachable path); this machine's earlier PROGRESS note saying otherwise is superseded. `assets/assets.go` embeds only `Settings.default.xml`; dist embed stays in root `main.go`. Note: until `frontend/dist` exists, any root-package build fails by design (docs/00 § 12.1).
11. **wails.json schema** — v2.10.2 (verified in module cache `internal/project/project.go`) uses FLAT keys (`outputfilename`, `frontend:build`, `info{companyName,productName,productVersion,copyright}`); the brief's `output.filename` phrasing matches no v2 schema key and was implemented as the real one. `build/windows/info.json` shipped per standard template shape (docs/00 does not require it; harmless for `wails build`).

## Agent roster (session 1)

| Agent | State | Output |
|---|---|---|
| benedict / celeste / alejandra | stopped early (wrong access) | — ignore |
| andre-hugo-doc1 | finished (98 calls) | docs/01 (1,319 lines) |
| sofia-mira-doc2 | finished (131 calls) | docs/02 (511 lines) |
| alexander-tomas-doc3 | finished (222 calls) | docs/03 (769 lines) |
| bjorn-phase15 | ✅ finished — all three stages delivered. Contract highlights for Stage 0/1: `internal/domain` is frozen (8 interfaces: `Converter` `ServiceAPI` `StoreAPI` `TemplateAPI` `Logger` `ClipboardAPI` `InstallerAPI` `Forwarder`; enums with text codecs; 27 bound methods / 7 events / 80 ms flush / 150 ms coalesce). Findings that change Phase-2 code: extension list is **62** (not 58) with `xcf` the only category asymmetry; ICO = single-entry BI_RGB DIB and ffmpeg hard-rejects >256×256; `OutputType.Avif` is missing from the legacy UI combo (16 entries) and an empty selection coerces to `None`; `en.resx` = 147 keys, dead keys = **7** ⇒ 154-key catalogs; bundled ffmpeg has libwebp+libaom (WebP/AVIF encode OK) but **no** xcf/RAW/heic/svg decoders; `OnSecondInstanceLaunch` takes `options.SecondInstanceData` (not `[]string`) and `windows.Options` has no `IconPath` | docs/00_MASTER_BLUEPRINT_GO_WAILS.md (2,255 lines), docs/AUDIT_REPORT.md, fixes into docs/01 (1,400), docs/02 (536), docs/03 (818) |
| stage0-coordinator (Phase 2 Stage 0) | ✅ finished — foundation locked, all hard gates green (see Stage 0 row above). Created: `go.mod`/`go.sum` (module github.com/apkgap/file-converter-go, go 1.22.0, wails v2.10.2 + x/sys v0.30.0 + x/image v0.24.0), `wails.json`, `tools/deps.go` (build-tagged dep pins), `assets/Settings.default.xml` (byte-copy, SHA-256 verified) + `assets/assets.go`, `build/windows/icon.ico` (byte-copy) + `build/windows/info.json`, `internal/domain/{doc,enums,keys,preset,settings,dto,events,errors,interfaces}.go` (verbatim docs/00 § 2/§ 3/§ 4/§ 14 — 6 enums + ConversionFlags + OfficeApplication, 17 setting keys + 2 legacy aliases, 63-entry category map, 62-entry extension list, 17-row compat matrix, 15 OutputType default-seed cases, 12 `Err*` + 13 `Exit*` codes, 9 interfaces, DTOs + Job + derived math), `frontend/` scaffold (React 18.3.1 / Vite 5.4.21 / TS 5.6.3 strict / Tailwind 3.4.19 / zustand 5.1.0 / @tanstack/react-virtual 3.14.28 / lucide-react 0.469.0 — 137 pkgs) + `src/types/domain.ts` mirror + compiling placeholder App. Deviations: gofmt whitespace only; placement choices (keys.go holds § 2.4, dto.go holds § 2.9/2.10 helpers + § 14 Job, cloneSettings→preset.go, stringsToLower→enums.go per § 2.5 note); "Open issues (Stage 0)" section below | Stage 0 row + "Open issues" above |
| Worker A (config/pathutil/diagnostics) | ✅ finished — full ledger in `BUILDLOG_A.md` (deviations 1–24, ACTUAL constructors for wiring, 67 pass/1 skip tests) | internal/{config,pathutil,diagnostics} |
| Worker B (converter/engine/clipboard) | ✅ finished — full ledger in `BUILDLOG_B.md` (10 deviations, 78 test fns incl. real ffmpeg/gs smoke, coverage matrix; incident log documents the Unicode near-miss cleanup — nothing of the real tree was lost) | internal/{converter,engine,clipboard} |
| Worker C (ipc/shell/main/app/launcher/i18n) | ✅ finished — full ledger in `BUILDLOG_C.md` (ACTUAL signatures section, 6 extra bound helpers note, exit-code chain, 28 catalogs). CAVEAT corrected in Phase 3: the "live binary verification" GUI claims were invalid — builds lacked `-tags production` (report D-1); headless verifications stood | main.go, app*.go, internal/{ipc,shell}, cmd/shell-launcher, assets/i18n |
| Worker D (frontend) | ✅ finished — full ledger in `BUILDLOG_D.md` (27/27 bound call sites, 7/7 events, mock-mode isolation, dist 31 files/628,972 B) | frontend/** |
| qa-release-engineer (Phase 3) | ✅ finished — all gates G1–G7 green against final binaries; 7 defects fixed at root cause (see `docs/QA_RELEASE_REPORT.md` § 10): **D-1** `-tags production` mandatory for any root build (previous GUI claims were stub no-ops), **D-2** middleware § 7.6 step-2 bounded walk-up so `build/bin/` resolves ffmpeg (4 new unit tests), **D-3** pre-startup ingest buffer/drain at the app boundary, **D-4** engine `sawWork` gate — no more phantom idle `jobs:completed` (2 new tests), **D-6** named pipe claimed in `main()` before `wails.Run` = authoritative single-instance gate (Wails v2.10.2 fold race under burst storms; 2B 44→550/550), **D-7** cancel-test sync/async flake fixed (48+ runs under CPU load clean). Delivered `tests/stress/` (550-file 2A/2B/2C/2D/G6 harness, `FC_QA_STRESS`-gated), `scripts/` (stress runner + context-menu bats), final `build/bin/` exes (SHA-256 in report § 12); user profile never polluted (Settings.user.xml hash verified before/after); legacy `FileConverter/` git-clean | docs/QA_RELEASE_REPORT.md, tests/stress/, scripts/, build/bin/, 6 source files changed |
| race-sweep-hardening (post-release) | ✅ finished — **race sweep DONE green**. First `go test -race` sweep (per-command `CGO_ENABLED=1` + `C:/Users/akega/tools/w64devkit/bin` gcc 16.2.0; production stays CGO_ENABLED=0) found 3 root-cause data races (19 trace blocks): **R1** chained-job State shared between Convert and the 40 ms mirror goroutine → mutex-guarded chained-state helpers `gif.go:201-218` (also closed the same latent pattern in office/cda); **R2** `ffmpegOutputParser` fed by both stdout+stderr scan goroutines unsynchronized → parser-internal mutex + `failure()` accessor `ffmpeg_progress.go:35-156`; **R3** engine `syncProgress` mutated `job.CurrentOutputIndex` while converters read it lock-free via `OutputPath()`, and `prepareJob` mutated the registered Job without the lock → engine-local `liveSlot` map + snapshot-publish prepare (queue.go:52-57/444/457-487, lifecycle.go:24-51/391), **zero domain edits**; plus the cancel partial-output survivor race (2C stress flake) fixed via `runTerminalSideEffects(job, running)` cleanup ownership (lifecycle.go:352-379). Gates 1–6 green incl. `-race -count=3` full sweep, CGO-free build/vet/test, rebuilt exes (main 13,196,288 B re-hashed; launcher byte-identical), --version rc0/“2.2” + --bogus-flag rc16 + SUBSYSTEM=2, 550-file stress 6/6 PASS (2C ×5 battery too) | docs/QA_RELEASE_REPORT.md “Addendum: Race sweep & concurrency fixes”, internal/converter/{gif,office,cda,ffmpeg_progress,ffmpeg,native}.go, internal/engine/{queue,lifecycle}.go, build/bin/ |
| rebrand-gconverter (post-race-sweep) | ✅ finished — **REBRAND DONE + registry-separation defect fixed**. Scope ledger in `docs/QA_RELEASE_REPORT.md` § "Rebrand: GConverter (addendum)" (R1–R6) + NAME MAPPING table above: module rename to `github.com/apkgap/gconverter` (76 sites / 54 files, go 1.22.0 + pinned deps byte-kept), `gconverter.exe` (13,193,728 B, sha 5dca3f1a…29c4ca) + `gconverter-launcher.exe` (3,259,392 B, sha 09b289b2…55a582f) rebuilt with `-tags production` and old exes deleted, runtime identity moved (UniqueId `GConverter-AF9B72B5…`, `\\.\pipe\GConverterIPC`, `gconverter-input-list` writer prefix + sweep isolation, window title/banner/launcher log), registry separation (`shell\GConverter` menu + `HKCU\Software\GConverter` app keys for Path/DisplayPresetIcons writers+readers; legacy `Software\FileConverter` only READ as launcher fallback with self-spawn guards via new pure `pickMainExe`; un-register migration courtesy — deletes only trees whose commands reference our four historical binary names, never legacy FileConverter.exe/CLSID/shellex — store guard split `assertManagedPath`/`assertManagedDeletionPath`; 4 new targeted tests + isolated real-registry planted-tree assertions), settings files `%LOCALAPPDATA%\FileConverter\*.xml` + `Conversion Archives` default DELIBERATELY unchanged (docs/00 v4 data-compat contract, decision in R2.3), CLI flags/codes/verbatim legacy literals kept (banner + Help UI + i18n rebranded: 240 value replacements across 25 catalog JSONs + 11 in catalog.ts, keys untouched), tsc+vite green, FC_QA_STRESS full 550 suite ok 181.2 s, live winreg E2E: unregister rc0 removed old trees → register rc0 built 3×161-subkey GConverter trees with Path=`build\bin\gconverter-launcher.exe`, legacy `Path` restored to `C:\Program Files\File Converter\FileConverter.exe` and proven untouched by the app → **REBRAND DONE** | go.mod + all .go imports, main.go, app.go, app_test unchanged-strings updated, wails.json, build/windows/info.json, internal/{shell,ipc,config} + cmd/shell-launcher (+tests), tests/stress, scripts/, assets/i18n/, frontend/**, docs/QA_RELEASE_REPORT.md, docs/COMPARISON_VS_LEGACY.md (pipe line), PROGRESS.md, build/bin/ |

| perf-ab-benchmark-b1b2 (2026-11-29) | ✅ DONE — **real A/B vs the installed ORIGINAL** (550-file datasets in `AB-เดิม (Batch)`/`AB-ใหม่ (Batch)`, 2 runs/side medians, RAM via 200 ms Get-Process WorkingSet64 sampler, user Settings.user.xml SHA asserted unchanged every original run; harness `tests/perf/` FC_AB=1-gated + `scripts/ab-bench.ps1`). Findings→fixes: **C-1** `app_upgrade.go` wrote `LastUpdateCheckDate` RFC3339 into the SHARED `%LOCALAPPDATA%\FileConverter\Registry.xml` → legacy `Registry.GetValue<long>` throws → modal "Error" blocked ALL original conversions (fixed: FILETIME write + tolerant read; `TestRegistryCheckDateLegacyFileTimeCompat`; live file repaired, one-time backup kept). **C-2** engine pool resolved at `engine.New()` before settings load → `MaximumNumberOfSimultaneousConversions` silently ignored — shipped "pool=2" history actually ran pool≈14 (fixed: resolve at `Start()`; `TestPoolResolvedAtStartNotNew` fails pre-fix w/ 6/6 running at setting 1). **B1 batch-fan**: optional `converter.BatchConverter` (NOT in frozen domain) — one ffmpeg per ≤25-file/<7000-char WebP/AVIF chunk with explicit `-map i:v`, groups balanced across free slots (greedy sizing measured 0.81× starvation → fixed), per-file verify→exact single-path fallback, cancel kills shared process + existing cleanup path, one pool slot per live group; kill switches `GCONVERTER_NO_BATCH_FAN`/`GCONVERTER_BATCH_MAX_FILES`. **B2**: sync.Pool RGBA for all geometry primitives (tracked ownership, foreign images never adopted), SetGCPercent(400) during ≥100-job drains (revert at drain), staging PNG BestCompression→BestSpeed (`writePNGLevel`; To Png output keeps BestCompression) — **WebP outputs byte-identical batch vs classic vs pre-session exe (3-way SHA proof, 24/24)**. Results (To Webp 550, medians): original 10.15 img/s · ours pre-session 20.1 (implicit 14) · post-fix **16.92 at pool=2 = 1.67× equal-pool win** (pre-B it was 3.91 = 0.39×) · **49.1 at pool=28 = 4.8×** (nobatch 46.7 @ 1.5 GB; batch@28 peaks 8.9 GB — chunk 12: 52.1 @ 4.8 GB, documented). Scale25→Jpg: 13.18 → **103.7 @ pool=2 (7.9×, lower RAM than original)**; 283 @ 28 (21.5×). B2 alone attribution: 3.91→8.17 (2.09×) pool=2 nobatch. Gates: CGO0 build/vet/test −count=1 all 15 pkgs RC=0 · race −count=2 engine/converter/root 0 warnings · FC_QA_STRESS final exe: 2A 550/550 @ 42.2 s 100% integrity, 2B 550/550 collisions=0, 2C batch-cancel 100 running → all ffmpeg dead 443 ms zero partials, 2D 50/50 clean; **G6 env-blocked** (user's live shell\GConverter trees → baseline guard; R6 lifecycle proof stands). New exes: gconverter.exe **13,739,008 B sha 9a8ba822…** (supersedes R5), launcher unchanged 3226c60e…; docs: `docs/PERF_AB_REPORT.md` (new), COMPARISON UPDATE rewritten, QA "Perf addendum" P1–P6; NO commits, legacy repo clean, %LOCALAPPDATA% settings file untouched | docs/PERF_AB_REPORT.md, tests/perf/{ab_bench,harness,dataset}_test.go+scripts, internal/engine/{batch_fan,gc_boost,queue,pool,lifecycle,options}.go, internal/converter/{batch,native_batch,native}.go, app_upgrade.go, app_test.go, main.go, build/bin/, PROGRESS/COMPARISON/QA docs |
| batch-progress-smoothing-b3 (2026-11-29) | ✅ DONE — **B1 batch-fan progress cliff fixed (reporting-only; speed win untouched)**. Empirical base: bundled ffmpeg 8.0.1 multi-still batches expose NO per-file stream signal (‑progress blocks report frame=0/total_size=0/out_time=N/A the whole run — output #0 counters only; WEBP/AVIF muxers write every chunk output within ~100 ms of exit), so classic time=/size= stream parsing cannot glide a batch bar. New `batchProgressMapper` (internal/converter/ffmpeg_progress.go): every unfinished item shares `v = max(prev, 0.10 + max(gt-ramp, verified-step) × 0.89)` — hyperbolic `gt = Δt/(Δt + max(chunk·τ, 0.35 s))` (strictly rising, never 1) with the step floor from the 80 ms output poller (non-empty + size-stable + the existing `batchOutputVerified` gate), τ = per-file EMA seeded 0.15 s WebP / 5 s AVIF and learned from real chunk durations. Monotonic per item, <100 % inside the batch (engine terminal transition owns the final jump to exactly 1.0), cancel freezes items at their last floor, chunk boundaries land exactly on done/total. ffmpeg args UNCHANGED (‑progress pipe:1 already ships in `baseArgs`; golden args tests + output byte-parity intact), cancel/cleanup semantics intact, engine untouched. Tests: mapper/observer/poller/cancel unit tests + real-ffmpeg 3-file smoke asserting intermediate progress >0 and <100 during the chunk (6 distinct values observed) + 100 %-guard added to the cancel smoke. Gates: vet/build/`go test -count=1 ./...` all green · `-race` (engine, converter, root; CGO=1 + w64devkit) 0 races · FC_QA_STRESS To Webp **550/550, 100% integrity** (2B/2C/2D/Scale25/Rotate all PASS; TestContextMenuHKCU6 fails on a pre-existing live-registry baseline only — 0.00s, code-path-independent). Throughput: same-session A/B, identical harness — no-poller control exe 58.66s/9.38 img/s vs B3 exe 58.54–58.57s/9.39–9.40 img/s → poller cost +0.2% (±10% gate held); absolute wall is above the morning PERF figure (32.5s/16.92) because the machine degraded mid-session — untouched code paths slowed too (classic no-batch run exceeded 10 min vs 67.4s in the morning, pure-Go Jpg scenarios −28%…−70%) · anti-slop 0 · `git -C FileConverter status --short` empty. New exe `build/bin/gconverter.exe` 13,751,808 B sha256 `94f3175a8afc95b5c2df9df63bd33e379fe0a8c80f885559585a5aba8c5806f5` (launcher unchanged). Model note appended to docs/PERF_AB_REPORT.md § B1 | internal/converter/{ffmpeg_progress,native_batch}.go, internal/converter/{batch_progress,batch_smoke}_test.go, docs/PERF_AB_REPORT.md, build/bin/, PROGRESS.md |

## Open issues (shell reconciliation, 2026-11-29)

- **S-1 — root-settings-command hotfix: live parity pending.** `internal/shell/verbs.go` now
  emits, for every class root (`*`, `Directory`, `Drive`), the Win11 `"(Default)" = "GConverter"`
  label AND the `shell\GConverter\command` subkey `"<gconverter-launcher.exe>" --settings`
  (clicking the root opens Settings instead of the "no associated app" popup — the user-facing
  bug fixed live on 2026-11-29; full ledger + gates in `BUILDLOG_SHELL.md`). The machines' LIVE
  trees were registered before the hotfix and still lack that key: deliver it by rebuilding and
  re-registering (Register button / `scripts/Install-ContextMenu.bat` /
  `gconverter.exe --register-shell-extension build\bin\gconverter-launcher.exe`) —
  `SyncFromPresets` additionally repairs a pre-hotfix tree on the next settings save (it counts as
  registered, see `IsRegistered`). Deliberately NOT patched live during the reconciliation pass
  (read-only registry forensics only; exe rebuild was out of that pass's write scope).
- **S-2 — provenance note:** an external IDE rewrote the `internal/shell` verb-tree shape
  (MUIVerb + SubCommands + numbered `\shell\NN_` cascade, 16-item cumulative cap) and its tests
  without a changelog; the reconciliation KEPT that shape (live-verified, cap-safe) and restored
  only the contract regressions (root label, root command). `BUILDLOG_C.md` "ACTUAL signatures"
  describes the PRE-rebrand `(Default)`-label layout and is superseded for `internal/shell` by
  `BUILDLOG_SHELL.md` § 1–2 (docs/ and BUILDLOG_C left untouched — read-only specs).
- **S-1 CLOSED-AS-REVERSED (2026-11-29, late):** the root-settings-command hotfix above was REMOVED from source — a classic verb owning both a root `\command` and submenu children never expands its submenu (production regression); the root is now a pure cascade parent, Settings lives solely in the `99_ConfigurePresets` leaf (`--settings`), `IsRegistered` no longer treats a root `\command` as evidence, `Unregister` sweeps stray remnants; gates 51/51 shell + whole-module green, exes rebuilt (`-tags production`), live tree regenerated command-free for all 3 classes; ledger: `BUILDLOG_SHELL.md` APPENDIX 2026-11-29 (late).
