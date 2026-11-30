# QA_RELEASE_REPORT — file-converter-go Phase 3 (Integration QA & Release)

**Role**: Phase-3 QA & Release Engineer
**Date**: 2026-11-28
**Brief**: `documentation/prompts/methodology/04_PHASE3_INTEGRATION_QA.md` (master), executed as the G1–G7 gate sequence.
**Scope authority**: entire `file-converter-go/` workspace; `../FileConverter/` read-only
(`git -C FileConverter status --short` → empty, verified at close); no commits/pushes anywhere.

---

## 1. Environment

| Item | Value |
|---|---|
| OS | Windows 11, non-elevated agent shell (HKLM paths unit-tested only) |
| Go | `go version go1.27.4 windows/amd64` (module declares `go 1.22.0`; deps pinned: wails v2.10.2, golang.org/x/sys v0.30.0, golang.org/x/image v0.24.0 — `go.sum` 7,294 B, byte-stable through the whole phase, **zero new modules**) |
| Node / npm | v24.16.0 / 11.13.0 |
| Shell | mvdan/sh (no grep/sed/head/wc/tee/sleep binaries), `powershell.exe`, `python 3.14` (console cp874 — all QA scripts escape output explicitly), `reg.exe`, `tasklist.exe`, `taskkill.exe` |
| CGO | `CGO_ENABLED=0` project rule; **no C compiler exists on this machine** |
| Middleware (bundled, executed — never embedded) | `FileConverter/Middleware/ffmpeg/ffmpeg.exe` 8.0.1-essentials (libwebp, libaom/avif, rubberband; NO xcf/RAW/heic/svg), `FileConverter/Middleware/gs/gswin64c.exe` + `gsdll64.dll` (Ghostscript 10.02.1) |
| Workspace path hazard | Thai Unicode + spaces (`OneDrive\เดสก์ท็อป\…`); every harness derives paths relatively (`os.Getwd` walks) — no literal retyping of the Unicode segment |

## 2. Build reality (documented environment deviations from AGENTS.md § 4 / docs/00 § 12)

1. **Wails CLI unavailable** (`go install` permission-blocked). Manual production build used:
   ```text
   cd frontend && npx tsc --noEmit && npm run build
   go build -trimpath -tags production -buildvcs=false -ldflags "-s -w -H windowsgui" -o build/bin/file-converter-go.exe .
   go build -trimpath -buildvcs=false -ldflags "-s -w -H windowsgui" -o build/bin/shell-launcher.exe ./cmd/shell-launcher
   ```
   ⚠️ **`-tags production` is MANDATORY** — this phase discovered that without a wails build tag the
   link pulls `internal/app/app_default_windows.go` (`//go:build !dev && !production && !bindings`),
   a stub that shows a **"Wails applications will not build without the correct build tags"** error
   MessageBox and `wails.Run` returns nil (exit 0, NO GUI, no conversions, silent no-op). All
   Phase-2 "manual build" notes (PROGRESS.md, BUILDLOG_C) omitted the tag; every gate in this
   report was run against tag-corrected binaries. → Fixed-defect D-1 below.
2. **`go test -race` impossible** (verbatim):
   ```text
   $ go test -race -count=1 ./internal/domain/
   go: -race requires cgo; enable cgo by setting CGO_ENABLED=1

   $ CGO_ENABLED=1 go test -race -count=1 ./internal/pathutil/
   # runtime/cgo
   cgo: C compiler "gcc" not found: exec: "gcc": executable file not found in %PATH%
   FAIL	github.com/apkgap/file-converter-go/internal/pathutil [build failed]
   ```
   Compensation (per brief): `-count=3` repeats of every suite this phase, GOMAXPROCS-heavy
   concurrency tests already present (500-goroutine UniquePath, 64×200 logger writers, 8×25 coalescer
   racing Add, 12-parallel pipe senders), and multi-hour real-GUI burst stress (2B) exercising the
   same locks from independent processes. `-race` must be re-run on a gcc CI box.

---

## 3. Gate matrix

| Gate | Result | Evidence summary |
|---|---|---|
| G1 static + unit + anti-slop | ✅ PASS | final `go vet ./...` 0 · `go build ./...` 0 · `go test -count=3 ./...` all 12 packages ok (§ 4) · forbidden-pattern scan 0 real hits |
| G2 contract integration | ✅ PASS (2 declared deltas documented) | 27/27 frozen bound methods both directions · 7/7 events name+payload matched · open issues #1/#2 fixed at wire level · `tsc --noEmit` 0, `vite build` ok, root exe rebuilt vs fresh dist |
| G3 headless CLI matrix (real exe) | ✅ PASS | `--version`→"2.2"/0 · `--bogus-flag`→16 · register-missing-value→11 (0x0B) · unreadable `--input-files`→3 (0x03) · both exes PE `SUBSYSTEM=2` · `--settings` GUI launch + programmatic WM_CLOSE exit 0 (window flash is the intended GUI) |
| G4 550-file real stress (2A + 2B) | ✅ PASS after fixes D-3/D-6 | 2A webp **550/550**, 82,020-char list, 40.4 s, 13.60 img/s, peak 727 MB, 100% integrity; Scale25 **550/550** 53.8 img/s; Rotate-right **550/550** 45.1 img/s; 2B storm **550/550**, 20.8 s, zero `(2)` collisions, single primary |
| G5 cancel + overwrite safety (2C/2D) | ✅ PASS (7.5 s / 1.6 s) | 500 queued → cancel at done=217 (6 live children) → all ffmpeg children gone **541 ms**, drain announced same tick, zero partial outputs, `Canceled.` on all 283 canceled; `_TEMP` dance + MoveInArchiveFolder 50/50 clean |
| G6 context menu HKCU lifecycle | ✅ PASS (2.98 s, re-run 3.14 s vs final bytes) | register→3 trees + Path + cascade + ConfigurePresets `--settings` verified via registry API; right-click sim converted `ทดสอบ คลิกขวา (test).png`; unregister removed ONLY our subtrees; `.png` class snapshot byte-identical |
| G7 packaging | ✅ PASS | final `-tags production -trimpath -ldflags "-s -w -H windowsgui" -buildvcs=false` builds; `go build ./...` + definitive `go test -count=3 ./...` RC=0; spot re-run of 2A-webp/2B/G6 against the exact shipped bytes PASS; sizes + SHA-256 in § 12; no binaries embedded |

## 4. G1 detail — static + unit

```text
$ go vet ./...          → exit 0
$ go build ./...        → exit 0
$ go test -count=3 ./...   (definitive, final source state)
ok  github.com/apkgap/file-converter-go             0.969s   (root: 12 tests incl. 2 new)
?   …/assets                                          [no test files]
ok  …/cmd/shell-launcher                            0.339s
ok  …/internal/clipboard                            0.320s
ok  …/internal/config                               0.891s
ok  …/internal/converter                            4.007s   (incl. 4 new middleware-resolution tests)
ok  …/internal/diagnostics                         24.971s
?   …/internal/domain                                 [no test files]
ok  …/internal/engine                                4.797s   (incl. 2 new drain-gate tests, D-7 stabilized)
ok  …/internal/ipc                                   7.278s
ok  …/internal/pathutil                              5.108s
ok  …/internal/shell                                 0.387s
ok  …/tests/stress                                   0.532s   (skip-clean without FC_QA_STRESS)
$ gofmt -l .          → empty
$ git -C FileConverter status --short → empty (legacy untouched)
```

**Anti-slop scan** over `./internal ./cmd ./frontend/src ./main.go ./app.go`
(`TODO|FIXME|not implemented|panic stubs|time.Sleep-in-production|_ = cmd.Run()` swallowed errors):

* `panic(` → 0 occurrences.
* `time.Sleep` → only inside `*_test.go` (legitimate test synchronization); none in converters.
* `_ = cmd.Run()` style error swallowing → none. One `_ = cmd.Process.Kill()` inside the cancel
  watchdog (`internal/converter/runner.go:78`) — kill-after-cancel is intentionally best-effort
  (process may already be gone); the runner's real results come from `cmd.Wait()` + pipes.
* `Converter not implemented for output file type` (3 sites) — **exempt**: verbatim legacy UI
  literal from `FileConverter/Application/FileConverter/ConversionJobs/ConversionJob_FFMPEG.cs:410`,
  normative in `documentation/specifications/01_COMPRESSION_ENGINE.md` § 4 (line 835 table row). Confirmed vs docs/01 § 4
  per gate rules.
* `omitted` → one prose match describing .NET `Version.ToString()` behavior ("a zero patch component
  is omitted", `internal/ipc/cli.go:36`) — not a truncation comment.

## 5. G2 detail — contract reconciliation

**Bound methods (both directions).** Go `*App` exported methods = **33**: the frozen 27 (all
implemented in `app_bound.go`, exact § 5.2 names/params) + **6 lifecycle helpers that Wails will
also bind on regeneration** (documented deviation, pre-notified in BUILDLOG_C):
`SetCommandLine(res ipc.ParseResult)`, `Wire(d AppDeps)`, `Log() domain.Logger`,
`FinalExitCode() int`, `T(key string, args ...any) string`,
`OnSecondInstanceLaunch(data options.SecondInstanceData)`.
`frontend/wailsjs/go/main/App.d.ts` / `App.js` carry exactly the frozen 27, both files 1:1,
all bodies `window.go.main.App.<Method>` convention, zero drift, and `frontend/src/**` imports
wailsjs only through `src/lib/wails.ts` (single-gateway rule verified: 0 other importers).
Regeneration (wails CLI) will therefore add 6 helper stubs to the shim — no frontend call site
depends on that; no action needed now.

**Events (7/7).** Frozen Go names (`internal/domain/events.go`) are emitted with domain constants —
`jobs:batch-updated` (engine batcher, 80 ms + forced terminal flushes), `queue:summary`,
`jobs:completed`, `app:auto-exit-countdown`, `app:navigate`, `diagnostics:entry` (20 Hz throttle +
array batching in `app.diagnosticPump`), `settings:changed`; the frontend subscribes the identical
7 strings once in `App.tsx` with unsubscribe cleanup.

**Wire fixes for the two frozen-spec contradictions (PROGRESS open issues):**
* **#1 `inputCategory`** — `domain.JobDTO` tag `json:"inputCategory"`; `frontend/src/types/domain.ts`
  reads `inputCategory` (optional legacy alias `category` normalized in `src/lib/wails.ts`).
* **#2 `jobs:completed {allSucceed}`** — frozen `domain.ConversionJobsTerminated` (no JSON tags) is
  mapped at the app boundary (`main.go engineEmitter` → `jobsCompletedPayload` `json:"allSucceed"`);
  pinned by `app_test.go TestJobsCompletedMapperWireShape` (`{"allSucceed":true}`) and by
  `TestEngineEmitterMapsFrozenTerminatedStruct`. Domain stays untouched (docs/00 § 15 rule).

**Frontend gate:**
```text
$ cd frontend && npx tsc --noEmit && npm run build
tsc --noEmit → exit 0
vite v5.4.21 ✓ 1617 modules transformed
dist/index.html 0.40 kB │ gzip 0.27 kB
dist/assets/index-9uRw4CsW.css 18.35 kB │ gzip 4.47 kB
dist/assets/index-B99tWASk.js 296.47 kB │ gzip 88.70 kB
✓ built in 2.65s   → 31 files / 628,972 B (incl. 28 locale JSONs copied to dist/locales/)
$ go build -trimpath -tags production … -o build/bin/file-converter-go.exe .   (rebuilt vs fresh dist)
```

## 6. G3 detail — headless CLI matrix on `build/bin/file-converter-go.exe` (real exe)

```text
--version                     → rc 0, stdout banner + "2.2" (legacy Version.ToString drops zero patch)
--bogus-flag                  → rc 16, stderr "Unknown application argument: '--bogus-flag'. (code 0x10)"
--register-shell-extension    → rc 11 (0x0B) "Invalid format. (code 0xB)"   [missing value]
--input-files <nonexistent>   → rc 3  (0x03) "Can't read input files list: … (code 0x3)"
```
All four headless paths exit **before any WebView/Wails init** (docs/00 § 8 fast-exit contract).

**PE subsystem (zero-console-flash, header parse via stdlib, no pefile):**
```text
build/bin/file-converter-go.exe  magic=0x20B subsystem=2 (GUI)
build/bin/shell-launcher.exe     magic=0x20B subsystem=2 (GUI)
```

**`--settings` GUI launch** (programmatic close): process stayed alive in session-1 desktop,
`taskkill /PID` (WM_CLOSE, no /F) → clean exit **rc 0** — auto-exit/shutdown path healthy.
A real window flash is EXPECTED here (that IS the requested GUI). Interactive settings-editing QA
remains a user item (§ 13).

**Middleware resolution from `build/bin/` (docs/00 § 7.6)**: verbatim § 7.6 step 2 assumed the exe
at the repo root; from `build/bin/` the literal probe misses and nothing resolved (single-file probe
timed out with no ffmpeg launch). → Fixed-defect D-2 (bounded parent walk). Proof after fix, from
`%LOCALAPPDATA%\FileConverter\Diagnostics.log` of the built exe:
```text
Execute command: C:\Users\…\gap-img\FileConverter\Middleware\ffmpeg\ffmpeg.exe -n -progress pipe:1 -i …
Conversion Succeed!
  output file '…probe (test).webp' timestamp changed
```
Resolution source = `legacy-middleware` (step 2 walk-up); step-4 PATH stays gs-only (unit-pinned:
ffmpeg NEVER resolves from PATH); env override + exe-dir precedence covered by the new tests.

## 7. G4 detail — real 550-file stress (`tests/stress/`, no mocks)

Dataset (generated in-session, kept under `%TEMP%` for inspection):
`%TEMP%\ทดสอบแปลงไฟล์ 550 รูป (Batch)\รูปที่_NNNN (ต้นฉบับ).<ext>` — 550 files:
180 PNG (alpha) / 130 JPG / 90 BMP / 80 GIF / 70 WebP (ffmpeg-encoded); dimensions
640×480, 1920×1080, **2560×1440**, **1023×769** (odd); every source `LastWriteTime = 2023-05-15T10:30:00Z`.

Metrics (production exe pool = user setting `MaximumNumberOfSimultaneousConversions=2`;
env/PATH stripped from the child, so § 7.6 resolution ran for real):

| Scenario (exact FullName) | Files | Outputs | Wall | Throughput | Peak RAM (combined GB working sets) | Integrity |
|---|---|---|---|---|---|---|
| 2A `To Webp` (list 82,020 chars > 8,000) | 550 | 550/550 | 40.4 s | **13.60 img/s** | 727.3 MB | 550/550 decode + RIFF/WEBP sig + UTC clone = **100%** |
| 2A `Scale 25%/To Jpg` | 550 | 550/550 | 10.2 s | **53.83 img/s** | 248.7 MB | dims = round(0.25·W/H) incl. 1023→256, ts 100% |
| 2A `Rotate right/To Jpg` | 550 | 550/550 | 12.2 s | **45.07 img/s** | 557.3 MB | dims swapped (ImageRotation=270 CCW app-semantics = CW 90°), ts 100% |
| 2B IPC storm (25×22 via shell-launcher, burst 130 ms) | 550 | 550/550 | 20.8 s | ~26 img/s | peak transient 9 procs → **single** persistent primary | zero `(2)` collisions, zero `_TEMP` |
| 2C engine cancel (pool 8, real ffmpeg) | 500 | done=217 + 283 canceled | 7.5 s total | | 6 children live at cancel → all dead in **541 ms** | 0 partial outputs, `Canceled.` on all 283 |
| 2D `_TEMP` + archive | 50 | 50/50 | 1.6 s | | | 50 archived originals, 0 `*_TEMP*` |

(2A webp throughput spread across the three runs: 40.4 / 42.4 / 40.4 s = 12.9–13.6 img/s at pool=2,
pure Go for the image path + one ffmpeg libwebp spawn per file; the Jpg presets run entirely in the
pure-Go pipeline, hence the ~4× throughput.)

Hard assertions that passed in all three 2A runs:
* temp `--input-files` list **deleted after ingestion** (asserted `!os.Stat(list)`);
* **zero leftover `file-converter-go.exe`/`ffmpeg.exe` processes** after polite close (tasklist diff vs baseline 0);
* **no `*_TEMP` / `*.intermediate.*` artifacts** in the dataset dir;
* same-extension inputs (`To Webp` over `.webp`, `To Jpg` over `.jpg`) correctly uniquified to `" (2)"`
  outputs (UniquePath reservation behavior);
* geometry re-verified through Go `image.DecodeConfig` (webp decoder = `golang.org/x/image/webp`
  header parse; the only Go-available webp config decoder — ffmpeg is the encoder of record).

Note on prompt wording: no catalog preset combines scale 0.5 + rotate 90; the real FullName strings
`Scale 25%/To Jpg` (ImageScale=0.25) and `Rotate right/To Jpg` (ImageRotation=270 CCW app-semantics
= clockwise 90°) were used per instruction ("verify exact preset names … use real FullName strings").

### 7.1 Scenario 2B (IPC burst) — defect found and fixed (twice)

First full-suite run **FAILED**: 44/550 outputs after 900 s. Root cause #1: during the primary's
WebView2 cold-start the coalescer does not exist yet; every `OnSecondInstanceLaunch` burst landing
in that window hit the `a.coalescer != nil` guard and was **silently dropped**. Fix: buffer
pre-ready ingest + drain at startup (D-3).

Second run (D-3 built) still failed: 132/550. Diagnostics forensics showed **multiple primary
processes** (per-session log analysis: one session received 18 forwards and enqueued nothing,
another ran 123 jobs with 6 drains). Root cause #2 (upstream): Wails v2.10.2
`SetupSingleInstance` creates the mutex, then registers the message window, then pumps; children
spawned inside a 120 ms storm race past `FindWindowW` (hwnd==0) and **start full second GUI
instances**, which then contend on the shared WebView2 user-data lock — those batches never
convert. Fix (D-6): `main()` binds `\\.\pipe\FileConverterGoIPC` (FIRST_PIPE_INSTANCE) **before any
Wails/WebView init**; the claimant is the authoritative primary, every other launch forwards its
own CLIOptions through the pipe (already buffered/drain-safe from D-3) and exits 0 without ever
creating a window. Wails SingleInstanceLock remains as supplementary channel.

Verified re-run with the final binaries (authoritative numbers § 7):
```text
25 launcher processes spawned in 130 ms (~5 ms apart)
single primary confirmed (peak concurrent instances during storm: 9 — non-claimants exited after forwarding)
RESULT 2B launches=25 files=550 burst=130ms outputs=550 collisions=0 singleInstance=true
--- PASS: TestIPCStorm2B (20.84s)
```

## 8. G5 detail — cancellation & overwrite safety

**2C** (engine driven directly in-process, REAL registry + REAL ffmpeg, pool 8, 500 small PNG→WebP):
```text
cancelling at done=217 running=8 queued=275 ffmpegprocs=6(baseline 0)
CancelAllRequests affected 283 jobs
all ffmpeg children gone 540.6618ms after cancel          → gate < 1,000 ms ✅
drain announced 540.6618ms after cancel                    → engine returns promptly ✅
final: webp outputs on disk == Done jobs (0 partial), 0 _TEMP/intermediate,
       every canceled DTO Failed with legacy "Canceled." message
```
(`stop-process -Force` was NOT used — the gate's child-kill contract is exercised through the
production cancel path: ctx kill + Job Object `KILL_ON_JOB_CLOSE` + `OnConversionFailed` cleanup.)

**2D** (engine harness, settings FIXTURE in-process — the user profile was never touched):
50 `.jpg` sources whose `(p)(f)` output path equals the input path, preset
`InputPostConversionAction=MoveInArchiveFolder`. After drain (allSucceed):
* 50 outputs carry the ORIGINAL names in the dataset dir, UTC LastWriteTime cloned;
* 50 originals sit in `<dataset>\Conversion Archives\` under their original file names;
* recursive walk → **0 `*_TEMP*` files remain** anywhere under the dataset tree.
Archive path = `dir(initialInputPath)\Conversion Archives` → temp-local by construction.

## 9. G6 detail — context menu (HKCU only)

Executed twice (standalone + in-suite) with identical results; registry inspected through the
real API (`golang.org/x/sys/windows/registry`) — deliberately **not** `reg.exe` text diffing,
whose redirected output uses the cp874 console codepage and garbles the Thai workspace path
(produced false negatives on the first attempt; product behavior was already correct).

* `--register-shell-extension <exe>` → rc 0. `HKCU\Software\Classes\{\*,Directory,Drive}\shell\FileConverter`
  created; `HKCU\Software\FileConverter` `Path` = **absolute Unicode exe path** (round-trips exactly);
  `To Webp\command` = `"<build\bin\shell-launcher.exe>" --conversion-preset "To Webp" "%1"`;
  `ConfigurePresets\command` contains `--settings`; folder cascade `Scale 25%\To Jpg\command` present.
* Right-click simulation: `shell-launcher.exe --conversion-preset "To Webp" "…\ทดสอบ คลิกขวา (test).png"`
  → pipe miss → spawn via registry Path → conversion produced the `.webp` end-to-end.
* `--unregister-shell-extension <exe>` → rc 0. **All three** `shell\FileConverter` trees gone;
  `Software\FileConverter` pruned when empty; class roots (`*`, `Directory`, `Drive`) themselves
  survived (only our subtree deleted).
* Unrelated class invariant: recursive snapshot (keys + string + binary values) of the user's REAL
  `HKCU\Software\Classes\.png` subtree — **byte-identical before/after**.
* **HKLM untouched** (agent non-elevated; `MachineAvailable()` gate keeps the HKLM mirror
  unit-tested only — declared manual item).

## 10. Fixed-defect list (production code first, root cause)

| # | Defect (found by) | Root cause | Fix | Files |
|---|---|---|---|---|
| **D-1** | Built GUI exe was a silent no-op: `wails.Run` returned nil after an "Error" MessageBox; no window, no conversions (G3/G4) | Manual build path (Phase-2 docs) omitted the required wails build tag; Go linked `internal/app/app_default_windows.go` (stub for `!dev && !production && !bindings`) | All production builds now use `-tags production`; report § 2 documents the requirement; leftover root exes deleted, `build/bin` consolidated | build invocation (recorded in PROGRESS.md + this report); `main.go` unchanged |
| **D-2** | Middleware § 7.6 step 2 could not resolve ffmpeg from the canonical `build/bin/` layout (probe produced no ffmpeg launch) | Blueprint literal assumes exe at repo root; build output sits 2 folders deeper | Step-2 probe walks up a bounded parent chain (max 6), source still reported `legacy-middleware`; § 7.6 order preserved; PATH-for-gs-only invariant pinned by new test | `internal/converter/middleware.go` (+ `resolveFromDirs` seam), `internal/converter/middleware_test.go` (4 new tests) |
| **D-3** | 2B burst storm lost batches during primary cold-start (44/550 first run) | `OnSecondInstanceLaunch`/pipe-forward could run in the cold-start window before `startup()` built the coalescer → nil-guard dropped the ingest | Pre-startup ingests buffered in `pendingIngest`, drained immediately after the coalescer exists; later ingests flow straight through | `app.go` (`handleIngestedOptions`/`deliverIngested`/startup drain), `app_test.go` `TestPreStartupIngestBuffersAndDrains` |
| **D-4** | Spurious `jobs:completed` fired on every GUI start with a conversion intent (observed in live diagnostics log: `terminated allSucceed=true done=0 failed=0` before any job) — prematurely arms the auto-exit countdown and violates § 5.3 "once per drain, 1:1 with legacy" | Engine pump announces a drain even when the queue was never worked; legacy only fired Terminated after the conversion thread actually ran | `sawWork` gate in engine: drain announcement requires registered work (or a post-drain batch), reset per drain | `internal/engine/queue.go`, `internal/engine/pool.go`, `internal/engine/drain_gate_test.go` (2 new tests) |
| **D-5** | Build-output hygiene: Worker C left root-level `file-converter-go.exe` (13,865,472 B, untagged debug build) + `shell-launcher.exe` (4,965,888 B) duplicates; `build/bin/` held two debug-console exes | Manual-build leftovers | Root duplicates deleted; `build/bin/` is the single output location (debug exes purged at G7 close) | filesystem (verified § 12) |
| **D-6** | 2B still lost 76% after D-3: diagnostics showed **multiple concurrent primary processes** with split queues (one instance buffered 18 forwards, another ran 123 jobs) | Upstream Wails v2.10.2 single-instance fold race: mutex is created before the message window, storm children see `FindWindowW`==0 and start full second GUI instances, which then die contending for the shared WebView2 user-data lock — their batches vanish | The named pipe is claimed in `main()` **before** `wails.Run` and becomes the authoritative primary gate: losers forward their CLIOptions through the pipe and exit 0 without ever creating a window; Wails SingleInstanceLock kept as supplementary | `main.go` (claim → forward → early exit), `app.go` (`ClaimIngestionEndpoint`/`ForwardOwnBatch` + startup reuse), `internal/ipc/coalescer.go` (`Claim*` codes) |
| **D-7** | `TestCancelInProgressAndOfficeRule` flaked (1–2 in 18) — and only under the CPU load of the concurrent stress suite | Test-side sync/async assumptions: the pump flips InProgress before the worker goroutine exists, and `Converter.Cancel` is dispatched `go` (by design). The assertions read flags with no window; two real interleavings (cancel-before-Convert, cancel-before-partial-write) both pass production behavior but fail the asserts | Test now gates on the honest preconditions (Convert entered AND partial slot written) and polls the async `canceled` flag — the assertions themselves are unchanged and stay strong: cancel still must kill Convert AND remove the partial output | `internal/engine/queue_test.go` (48 iterations + 4×3 under 12-core CPU burn: 0 fails) |

**Harness-side corrections (not product):** probe list files written in Python text mode emitted
`...png\r\r\n` → an empty path entry → one legitimately-failed job (`The input file type is not
compatible…`, silent by design, mirroring the legacy ReadLine loop that also yields empty lines).
Harness switched to byte-exact CRLF writes. Not a defect: legacy .NET ingestion behaves identically.

## 11. Declared gaps & shipped legacy-bug fixes (unchanged from Phase-2 ledgers, verified present)

Declared gaps (docs/00 § 7.5, empirically confirmed by § 7.6 probes): bundled ffmpeg 8.0.1-essentials
has **no XCF / RAW (CR2/NEF/ARW/DNG…) / HEIC / SVG decoders** → inputs of those extensions fail with
the verbatim legacy compatibility/unsupported messages; no `magick.exe` exists on this machine
(pure-Go image pipeline instead — docs/00 § 7). Office COM paths fail cleanly with
`ErrorMicrosoft*IsNotAvailable` on this machine (no Office installed) — the capability-probe failure
path is the tested contract; LibreOffice fallback untested (not installed).

Legacy-bug fixes shipped (deliberate deviations, all on record):
1. **Excel page count** — last-worksheet-only legacy bug NOT reproduced; page counts are summed over all worksheets (BUILDLOG_B deviation 1).
2. **Avif selectable** — legacy UI combo omitted `Avif` (16 entries); the port renders all 17 OutputTypes and Avif is selectable (BUILDLOG_D matrix; `docs/00 § 16` fix).
3. **Upgrade chain not reproduced** — the legacy install-on-exit chain is dead code (null-out bug UpgradeService.cs:244); the port returns the URL and opens it, never spawns the broken chain (docs/03 § 7 A1).
4. **DisplayPresetIcons writer added** — legacy registry value had no writer in the repo; Worker A added `SetDisplayPresetIcons(bool)` (REG_SZ "True"/"False", readable by the legacy case-insensitive parser) so the Settings toggle persists.
5. Extension-less input crash quirk (factory Q1, `Substring(1)` throw) consciously fixed (BUILDLOG_B deviation 9).

## 12. G7 — final binaries, sizes, integrity, portable layout

Final builds (`-trimpath -tags production -buildvcs=false -ldflags "-s -w -H windowsgui"` for the
main exe; launcher without the wails tag — it imports no Wails), containing every production fix
D-1…D-6; `go build ./...` + `go test -count=3 ./...` re-verified green against this exact source;
`git -C FileConverter status --short` empty.

| Artifact | Path | Size | SHA-256 |
|---|---|---|---|
| Main app | `file-converter-go/build/bin/file-converter-go.exe` | **13,187,072 B (12.58 MB)** | `8ae0a46755a8118cfe3ea2939f47a138f2dcf43e2a90c1d57523a425bac3da90` |
| Shell launcher | `file-converter-go/build/bin/shell-launcher.exe` | **3,257,856 B (3.11 MB)** | `ca27d69915b82a31e0ae9bc086fb9a3fc48e2427de350e2a8779f33ec023f953` |

`build/bin/` contains ONLY these two files (debug/interim exes removed). No stray exes remain at
the project root (`file-converter-go.exe`, `shell-launcher.exe` deleted — D-5).

**Final-binary re-verification** (post-fix bytes, § 10 D-1…D-7 all in the link):
```text
go vet ./... · go build ./...          → 0
go test -count=3 ./...                 → RC=0, all packages (log fc-final-count3)
--version / --bogus-flag / register-missing / unreadable-list → 0 / 16 / 11 / 3  (re-checked)
TestStress550ToWebp   → PASS 40.4 s   13.60 img/s   550/550   (646–727 MB peak band, 3 runs)
TestIPCStorm2B        → PASS 20.8 s   550/550       collisions=0 singleInstance=true
TestContextMenuHKCU6  → PASS  3.1 s   full lifecycle + .png byte-identical
```

**Size budget (user addition):**
* Targets: launcher **3.11 MB < 4 MB ✅** (no Wails import; deps = domain/ipc + x/sys). Main exe
  **12.58 MB** — narrowly over the 12 MB target; explained below, no functional gate was weakened
  for size and none was cut to gain it.
* The main exe unavoidably links the real wails v2 windows frontend + WebView2 glue once
  `-tags production` is on (the untagged 9.7 MB link measured earlier is the BROKEN stub build —
  D-1 — its smaller size is meaningless). Embedded payloads audited: exactly the three allowed
  embeds (`frontend/dist` 628,972 B + `assets/i18n` 325,072 B + `assets/Settings.default.xml`
  97,832 B ≈ 1.05 MB of the binary); `assets/assets.go`'s Settings copy is not imported by the exe.
  An optional UPX/LZMA post-compile step (tool not present in this sandbox) is the conventional
  next lever (~30% typical on Go GUI exes) and is noted for the user.
  **No middleware binary is embedded anywhere** (`go:embed` sites: 4, all text/JSON/dist — verified
  in this report), so ffmpeg/gs stay runtime-resolved per § 7.6 and updatable independently.
* Installed footprint reality: external middleware dominates — `ffmpeg.exe` 99,264,000 B (~94.7 MB)
  + `gswin64c.exe` 93,696 B + `gsdll64.dll` 24,608,256 B (~23.5 MB).
* **Portable layout**: a release folder = `file-converter-go.exe` + `shell-launcher.exe` (+ optional
  `Middleware` files flat next to the exe → § 7.6 step 1). Dev checkout layout = repo sibling
  `FileConverter/Middleware` (step 2 walk-up, D-2). CI can inject any location via
  `FILE_CONVERTER_GO_MIDDLEWARE` (step 3). Context-menu registration is provided by
  `scripts/Install-ContextMenu.bat` / `scripts/Uninstall-ContextMenu.bat` (HKCU only, no elevation);
  stress runner `scripts/run-stress-500.ps1` (+ `FC_QA_STRESS=1`/`FC_QA_COUNT` gates in `tests/stress`).

### Appendix — optional future slim paths (no code changes now)
(a) **Installer-side feature packs**: ship the image-only app (12.58 MB + 3.11 MB launcher) and
download ffmpeg only when the user first uses a video/audio/AVIF/WebP path; Ghostscript only for
PDF paths. § 7.6 already supports every landing spot (exe-dir, env, PATH-for-gs), so the installer
alone can decide placement.
(b) **User-provided ffmpeg detection**: resolution order already falls back to `PATH` for
`gswin64c.exe` and to env/exe-dir for ffmpeg; a "use system ffmpeg" opt-in (with a big
output-reproducibility warning, since § 7.6 deliberately freezes ffmpeg against PATH for output
parity) would drop the 94.7 MB payload entirely.
(c) **Custom-stripped ffmpeg build**: the bundled essentials build carries x264/x265/amf/cuda etc.;
an image-only build (libwebp + libaom + png/gif demuxers) is typically < 20 MB vs 94.7 MB.

## 13. Manual acceptance checklist (for the user)

1. **Real Explorer right-click**: select ~500 files (Thai names + spaces) in Explorer → File
   Converter submenu (Shift-click for Directory/Drive entries) → confirm ONE window opens and the
   whole selection lands in one queue; verify submenu cascade mirrors current Settings (add a
   preset → Register/Refresh → submenu updates).
2. **Thai-locale UI spot check**: Settings → Application → Language = ไทย → every view re-renders
   (queue header, auto-exit countdown text, preset tree enum names); restart and confirm persistence
   (`ApplicationLanguageName` in `Settings.user.xml`).
3. **GPU/console-flash observation**: with a battery of right-click conversions, watch for any black
   console window (should be zero — all exes `SUBSYSTEM=2` and children spawned `CREATE_NO_WINDOW`);
   observe WebView2 GPU behavior on flaky drivers (`windows.Options.WebviewGpuIsDisabled` is the
   escape hatch if the GPU process crashes visibly).
4. **HKLM elevated install**: run the exe elevated and register — verify the HKLM mirror branch
   (`MachineAvailable()` path) writes/removes under `HKLM\Software\Classes` in a VM.
5. **Office chain**: install LibreOffice or MS Office and convert a .docx/.xlsx/.pptx set (COM
   dispatch + fallback export + "Pdf to image" chain per-page numbering).
6. **CD-DA**: insert an audio CD and run "To Mp3" on `CD1:` (native IOCTL reader is unit-tested;
   no CD drive exists on this machine).

## 14. Release status

**Open product defects: 0.** Every automated gate (G1–G7) ran green against the exact shipped
binaries; the seven defects found during this phase (D-1…D-7) are fixed at root cause, regression-
tested, and re-verified (see § 10). No test was weakened to pass: D-7 tightened a test's
preconditions to match the engine's deliberately asynchronous cancel contract while keeping every
assertion.

Remaining items are **manual-acceptance only** (§ 13) and environment deviations, recorded, not
hidden:
- `go test -race` — toolchain-impossible here (no C compiler + CGO_ENABLED=0 rule); compensate
  now on any gcc CI box.
- `wails build` regeneration of `frontend/wailsjs` — CLI blocked; hand-written shims are
  byte-verified against the § 5.2/§ 5.4 contract; regeneration must add exactly the 6 helper
  bindings (§ 5) and nothing else.
- Windows icon resource in the PE (docs/00 § 8.1 Phase-3 packaging item) — requires
  `wails build`/syso tooling; falls back to the default icon (cosmetic, tracked as packaging
  follow-up, NOT a functional defect: all gates are icon-independent).
- HKLM mirror of the shell installer — unit-tested with a temp HKCU root (Worker C's
  `registry_real_test.go`); needs one elevated real-HKLM pass on a VM (§ 13.4).

## 15. Quick-start (user)

```text
# build (no wails CLI needed):
cd frontend && npm install --no-audit --no-fund && npm run build && cd ..
go build -trimpath -tags production -buildvcs=false -ldflags "-s -w -H windowsgui" -o build/bin/file-converter-go.exe .
go build -trimpath -buildvcs=false -ldflags "-s -w -H windowsgui" -o build/bin/shell-launcher.exe ./cmd/shell-launcher

# install per-user context menu (no elevation):
scripts\Install-ContextMenu.bat          # or: build\bin\file-converter-go.exe --register-shell-extension <abs path to exe>

# convert 500+ files from CLI (bypasses Explorer's 8000-char limit):
build\bin\file-converter-go.exe --conversion-preset "To Webp" --input-files list.txt

# stress gates (minutes; needs FC_QA_STRESS=1):
powershell -File scripts\run-stress-500.ps1

# uninstall:
scripts\Uninstall-ContextMenu.bat
```
Middleware placement for a portable bundle: drop `ffmpeg\ffmpeg.exe` and/or `gs\gswin64c.exe` +
`gsdll64.dll` next to the exe (installed layout), or keep the dev-checkout sibling
`..\FileConverter\Middleware` (resolved by the bounded walk-up), or set
`FILE_CONVERTER_GO_MIDDLEWARE`.


---

*Phase-3 harness inventory*: `tests/stress/{doc.go,dataset_test.go,runner_test.go,engine_test.go,
storm_2b_test.go,contextmenu_test.go,stress_500_test.go}`,
`scripts/{run-stress-500.ps1,Install-ContextMenu.bat,Uninstall-ContextMenu.bat}`.
Environment variables: `FC_QA_STRESS=1` (enable long gates), `FC_QA_COUNT=N` (smoke subset),
`FC_QA_FFMPEG=path` (generator ffmpeg override).


---

## Addendum: Race sweep & concurrency fixes (post-first-release)

Date: 2026-11-28. Toolchain note: a portable gcc (w64devkit, GCC 16.2.0, `C:/Users/akega/tools/w64devkit/bin`) is now installed at a NON-PATH location; `-race` runs are done per-command with
`CGO_ENABLED=1` + PATH prepend only. **The production invariant is untouched: every build/test/release
command in this addendum that produces shipped artifacts runs `CGO_ENABLED=0`; `go.mod` requirements
unchanged (x/sys v0.30.0, x/image v0.24.0, wails v2.10.2).**

### A1. What the first `-race` sweep found

`go test -race -count=1 ./...` (full log: workspace `.crush/shell-output/output-2679733443.log`) produced
**19 WARNING: DATA RACE blocks**, 100% collapsing into 3 root causes. Packages `internal/converter` and
`internal/engine` FAILed; everything else ok under `-race`.

| # | Trace sites (pre-fix) | Conflicting goroutines |
|---|---|---|
| **R1** | `gif.go:141` write ↔ `gif.go:181` read (mirror goroutine started at `gif.go:166`); same-class pairs `:125/:127/:129` ↔ `:177` | `gifConverter.Convert` driver ↔ the 40 ms progress-mirror goroutine |
| **R2** | `ffmpeg_progress.go:65` write (`parseStderrLine`) ↔ `ffmpeg_progress.go:132` read (`currentProgress`) — sink at `ffmpeg.go:147`, scan goroutines at `runner.go:85-86` | STDERR scan goroutine ↔ STDOUT scan goroutine of one `RunHidden` run (one parser, two writers/readers) |
| **R3** | `queue.go:424` write (`syncProgress` → `job.CurrentOutputIndex`) ↔ `dto.go:122/125/128` read (`domain.Job.OutputPath()`) from `fakes_test.go:147/162`-style converter `Convert` bodies; 17 blocks via `flushNow` (batcher.go:34), `Jobs()` (queue.go:239), `Summary()` (queue.go:251), `runJob` (lifecycle.go:189/223) | engine merge writers (batcher + every syncProgress caller) ↔ converter goroutines reading the shared Job lock-free |

### A2. Root cause & fix per race

**R1 — chained-job state unsynchronized (internal/converter).**
Root cause: a chained stage job (`*domain.Job` created by `Registry.prepareInner*`) is shared between the
Convert goroutine (writes `State`/`ErrorMessage` to drive the stage) and the legacy-parity 40 ms mirror
goroutine (reads `State` each tick, like `ConversionJob_Gif.UpdateProgress`). No lock guarded the inner
job. The identical latent pattern existed in all three chain converters (`gif.go`, `office.go`, `cda.go`)
even though only the gif smoke test exposed it.
Fix: `setChainedState` / `failChained` / `readChainedState` helpers (`internal/converter/gif.go:201-218`)
funnel EVERY mutable chained-job access through the owning converter's existing mutex — sites:
`gif.go:125,127,129,140,143,152` (writes) + `gif.go:175,180` (mirror reads); `office.go:197,199,206` +
mirror `office.go:249`; `cda.go:202,206,213` + mirror `cda.go:254`. `innerFailure` keeps reading
`ErrorMessage` on the driving goroutine (single writer; the mirror never reads it). Lock discipline: the
mutex is only ever held for field access — never across `pngConv.Convert`, so mirroring still ticks
during conversion (legacy behavior), and no lock-order cycle exists (registry mutex never nests under it).

**R2 — ffmpegOutputParser fed by two scan goroutines (internal/converter).**
Root cause: `RunHidden` scans stdout and stderr on dedicated goroutines (runner.go:85-86) and both call
the same sink; the per-run `ffmpegOutputParser` had zero synchronization: `parseStderrLine` (stderr
scanner) wrote `fileDurationTicks/haveStderrDur/progress/failed/failureLine` while `parseStdoutLine`
(stdout scanner) wrote `progressSeenSec` and `currentProgress` was read from whichever scanner ran the
sink last (ffmpeg.go:147).
Fix: `sync.Mutex` inside the parser (`ffmpeg_progress.go:35`) + locked bodies for `parseStderrLine` (:52),
`parseStdoutLine` (:105), `setStdoutDuration` (:131), `currentProgress` (:142), and a new `failure()`
accessor (:153) replacing the direct `parser.failed`/`parser.failureLine` reads at `ffmpeg.go:170` and
`native.go:310/321`. Regexes are package-level and immutable (concurrent-safe). The other `RunHidden`
sinks (gswin.go, office_fallback.go, native still-image stderr-only sink) each touch their captured
state from a single scanner branch — verified race-free, unchanged.

**R3 — engine mutating the shared domain.Job outside every reader's discipline (internal/engine).**
Root cause: two layers.
(a) *Reported*: `syncProgress` wrote `job.CurrentOutputIndex` (queue.go:424) under `e.mu` — but the
converter goroutine running `Convert` reads that very field **lock-free** via `domain.Job.OutputPath()`
(dto.go:122-128), so writer-side locking could never make this safe.
(b) *Latent companion*: `prepareJob` mutated the REGISTERED `*domain.Job` (InputPath/Converter/
OutputPaths/CurrentOutputIndex/StateFlags/State/UserState/SlotsAssigned, lifecycle.go pre-fix lines
25-137) with NO lock at all, while the batcher's `syncProgress`/`dtoLocked` read those fields under
`e.mu` and the pump flipped `State`/`StartTime` under `e.mu`.
Fix (engine-side only, ZERO domain edits — see A4):
- Live slot cursor moved to an engine-local `Engine.liveSlot map[string]int` (queue.go:52-57, init :99);
  `syncProgress` merges there (queue.go:444) and NEVER touches `job.CurrentOutputIndex` while the job
  runs. All liveSlot access is under the same `e.mu` that serializes every DTO/snapshot reader.
- `dtoLocked` resolves the wire-visible `OutputPath` via `outputPathLocked`/`clampSlotPath`
  (queue.go:457-479), reproducing the legacy index-clamping of `ConversionJob.cs:73-94` exactly; value
  is identical to what the old in-place merge produced at every merge point.
- `runJob` persists the final cursor back into `job.CurrentOutputIndex` via `finalizeSlotLocked`
  (queue.go:482-487) only AFTER `Convert` has returned (no lock-free reader remains) — called at
  lifecycle.go:191 (early-bail path), :229 (terminal block), with the map entry dropped at :263 next to
  `ClearProgress` so entries cannot outlive jobs.
- `prepareJob` now stages the ENTIRE sequence on a thread-local copy (`prepareStaged`, lifecycle.go:51,
  `markFailedStaged` :391) and publishes into the registered job at one point while holding `e.mu`
  (lifecycle.go:24-47); the staging snapshot itself is taken under the lock. A cancel that lands during
  prepare (`CancelRequested`) is preserved by the publish merge instead of being overwritten.

**Extra — cancel partial-output survivor race (found by the Gate-6 rerun, fixed at root cause, NOT one of
the 3 races).** The official stress rerun failed 1 of 3 `TestCancelMidBatch2C` runs with
"partial outputs survived: 225 webp files for 217 Done jobs" (then 218 vs 217 — survivors == in-flight
ffmpeg children at cancel). Pre-existing timing bug: `CancelAllRequests`/`CancelJob` ran the optimistic
`runTerminalSideEffects` delete while the child was still writing, set `cleanedUp[id]`, and the killed
ffmpeg then re-created its partial file; the authoritative post-Convert `onConversionFailed` was
suppressed by that token. Fix: `runTerminalSideEffects(job, running)` (lifecycle.go:352-379) still
deletes early for responsiveness but NO LONGER claims cleanup ownership for jobs whose `Convert` is live
(caller sites queue.go:213, 246) — `onConversionFailed` runs the definitive delete once the converter
has returned and the child is dead. The stress test itself was NOT modified. Verified: `-count=5` 2C
battery green + full package rerun green (A3.6).

### A3. Gate matrix (verbatim, trimmed to result lines)

**Gate 1 — `go vet ./...` with CGO_ENABLED=1 + gcc PATH**
```text
GATE1_VET_CGO_OK            (exit 0, no diagnostics)
```

**Gate 2 — race sweeps, all packages, zero `WARNING: DATA RACE`:**
```text
$ go test -race -count=1 ./...   (gcc 16.2.0 on PATH, CGO_ENABLED=1)
ok  github.com/apkgap/file-converter-go  1.920s
ok  .../cmd/shell-launcher  1.240s      ok .../internal/clipboard  1.232s
ok  .../internal/config     1.891s     ok .../internal/converter  6.557s
ok  .../internal/diagnostics 8.429s    ?  .../internal/domain [no test files]
ok  .../internal/engine     2.751s     ok .../internal/ipc  3.594s
ok  .../internal/pathutil   3.085s     ok .../internal/shell  1.298s
ok  .../tests/stress        1.305s
RACE1_EXIT=0
$ go test -race -count=3 ./...
  (same 12 packages ok; converter 18.933s, diagnostics 23.392s, engine 5.719s, stress 1.408s)
RACE3_EXIT=0
```
Both sweeps re-run (count=1 AND count=3) AFTER the final cancel-race fix — same green result.

**Gate 3 — CGO-free production invariant:**
```text
CGO_ENABLED=0 go build ./...   → BUILD_RC=0
CGO_ENABLED=0 go vet   ./...   → VET_RC=0
CGO_ENABLED=0 go test -count=1 ./... → TEST_RC=0 (all 10 test pkgs ok, stress env-gated subset)
```

**Gate 4 — rebuilt release binaries (QA-exact commands, CGO_ENABLED=0):**
```text
go build -trimpath -tags production -buildvcs=false -ldflags "-s -w -H windowsgui" -o build/bin/file-converter-go.exe .
go build -trimpath -buildvcs=false -ldflags "-s -w -H windowsgui" -o build/bin/shell-launcher.exe ./cmd/shell-launcher
build/bin/file-converter-go.exe  size=13196288  sha256=4297577cbbfa2dd6e19204de52883dbc1542b12e1bb2a611c84437780e6377fe
build/bin/shell-launcher.exe     size=3257856   sha256=ca27d69915b82a31e0ae9bc086fb9a3fc48e2427de350e2a8779f33ec023f953
```
| Artifact | Size | SHA-256 | vs § 12 |
|---|---|---|---|
| file-converter-go.exe | **13,196,288 B (12.59 MB)** | `4297577cbbfa2dd6e19204de52883dbc1542b12e1bb2a611c84437780e6377fe` | SUPERSEDES § 12 (13,187,072 B / 8ae0a467…): +9,216 B from the sync fixes |
| shell-launcher.exe | 3,257,856 B (3.11 MB) | `ca27d69915b82a31e0ae9bc086fb9a3fc48e2427de350e2a8779f33ec023f953` | **byte-identical** to § 12 (launcher deps untouched; -race toolchain never entered its link) |

**Gate 5 — headless smoke on the rebuilt exe:**
```text
--version    rc=0  stdout tail "2.2"   ("File Converter v2.2 (64 bits)")
--bogus-flag rc=16 "Unknown application argument: '--bogus-flag'. (code 0x10)"
file-converter-go.exe  PE magic=0x20b subsystem=2 (GUI)
shell-launcher.exe     PE magic=0x20b subsystem=2 (GUI)
```

**Gate 6 — full stress package (`FC_QA_STRESS=1 go test -count=1 -timeout=30m -v ./tests/stress/`):**
```text
--- PASS: TestContextMenuHKCU6 (2.99s)   register→right-click-sim→unregister clean, .png snapshot intact
--- PASS: TestCancelMidBatch2C (7.59s)   children gone 560.4ms after cancel; drain 560.4ms; no survivors
--- PASS: TestTempArchive2D (1.57s)
--- PASS: TestIPCStorm2B (21.06s)        RESULT 2B launches=25 files=550 burst=136ms outputs=550 collisions=0 singleInstance=true
--- PASS: TestStress550ToWebp (123.48s)  RESULT scenario="To Webp" files=550 wall=44.524s throughput=12.35 img/s peakRAM=671.3MB decodeDimFail=0 tsFail=0 sigFail=0
--- PASS: TestStress550JpgScale25 (13.38s)      RESULT files=550 wall=10.215s throughput=53.84 img/s peakRAM=259.3MB
--- PASS: TestStress550JpgRotateRight (14.60s)  RESULT files=550 wall=12.201s throughput=45.08 img/s peakRAM=543.7MB
PASS; ok tests/stress 185.351s; STRESS_RC=0   (total wall ≈ 3.1 min)
```

### A4. Contract ledger for this change set

- **domain: ZERO edits.** (No justification needed under the Phase-2 freeze — R3 was fixed entirely
  engine-side; `domain.Job`, JSON/XML tags, DTOs, `OutputPath()` semantics untouched.)
- 27 frozen bound methods, 7 event names/payloads, error model, exit codes: untouched.
- Legacy parity preserved: mirror loops still tick 40 ms DURING stage conversion (mutex held only for
  field access, never across converter calls); DTO `OutputPath` slot-clamping verbatim; `cleanedUp`
  idempotence kept where it was correct (non-running jobs).
- No test weakened: `tests/stress/` unchanged; `internal/engine` test files unchanged.
- `FileConverter/` git status empty (re-verified); docs/00–03, prompts/, frontend/ untouched.
- Files changed: `internal/converter/{gif,office,cda,ffmpeg_progress,ffmpeg,native}.go`,
  `internal/engine/{queue,lifecycle}.go`.

### A5. Release-status amendment

§ 14's **"Open product defects: 0"** stands — with the explicit scope it was written under: every gate
there is non-`-race` (the § 2 toolchain limitation), and this addendum proves that scope had three
uncaught data races. They are now fixed at root cause (A2) and the release is **race-proven**: `-race`
`-count=1` AND `-count=3` full sweeps green with gcc 16.2.0, CGO_ENABLED=0 production invariant intact,
release binaries rebuilt and re-smoked, stress suite green. Final shipped artifacts = the § A3/G4 table
(supersedes § 12). CI note for the future: race sweeps need ONLY the per-command
`CGO_ENABLED=1 + w64devkit PATH` opt-in; nothing about the production build changes.


---

## Rebrand: GConverter (addendum)

Date: 2026-11-28 (same day as the race-sweep addendum). Scope: **program rename to GConverter**
across module, binaries, runtime identity, registry layout, CLI/banner text and frontend branding.
The project FOLDER stays `file-converter-go/`. Contract rule respected throughout: JSON/XML wire
shapes, bound method names and event names are UNCHANGED; only branding strings moved.

### R1. Name mapping (authoritative)

| Surface | Old | New |
|---|---|---|
| Go module | `github.com/apkgap/file-converter-go` | `github.com/apkgap/gconverter` |
| Main exe | `build/bin/file-converter-go.exe` | `build/bin/gconverter.exe` |
| Launcher exe | `build/bin/shell-launcher.exe` | `build/bin/gconverter-launcher.exe` |
| wails.json | outputfilename `file-converter-go`, productName `File Converter` | outputfilename `gconverter`, productName `GConverter` |
| Window title / HTML `<title>` | "File Converter" | "GConverter" |
| SingleInstanceLock UniqueId | `FileConverterGo-AF9B72B5-F4E4-44B0-A3D9-B55B748EFE90` | `GConverter-AF9B72B5-F4E4-44B0-A3D9-B55B748EFE90` (GUID part kept) |
| Named pipe | `\\.\pipe\FileConverterGoIPC` | `\\.\pipe\GConverterIPC` |
| Temp input-list prefix (writer) | `file-converter-input-list[-N].txt` | `gconverter-input-list[-N].txt` (sweep matches the new prefix only; the `--input-files` READER accepts any path, unchanged) |
| Context-menu verb tree | `HKCU\Software\Classes\{*\|Directory\|Drive}\shell\FileConverter` (label "File Converter") | `...\shell\GConverter` (label "GConverter") |
| App settings/paths key | `HKCU\Software\FileConverter` (`Path`, `DisplayPresetIcons`) | `HKCU\Software\GConverter` (`Path`, `DisplayPresetIcons`) |
| Settings FILES (deliberately UNCHANGED) | `%LOCALAPPDATA%\FileConverter\Settings.user.xml` + `Registry.xml` | same (data-compat) |
| Archive folder default | `Conversion Archives` | same (data-compat) |
| Banner text | `File Converter v2.2 (64 bits)` | `GConverter v2.2 (64 bits)` (`--version` still prints exactly `2.2`) |
| Frontend package name | `file-converter-go` | `gconverter` |

### R2. Registry-separation defect — fix (this is the behaviour change, not just cosmetics)

Pre-rebrand, our installer shared BOTH the legacy product's menu key (`shell\FileConverter`) and its
app key (`Software\FileConverter`), so installing alongside (or over) legacy File Converter 2.2.0
risked clobbering the MSI's `Path` value — which it demonstrably did on this machine (it held our
`build\bin\shell-launcher.exe`).

Now:
1. **Menu tree** → `shell\GConverter` everywhere (Register/Unregister/SyncFromPresets/IsRegistered/
   BuildVerbTree + all tests). `MenuKeyName`/`MenuTitle` constants moved; the old name survives only as
   `LegacyMenuKeyName` for courtesy cleanup (below).
2. **App keys** → `HKCU\Software\GConverter` for `Path` + `DisplayPresetIcons` (writers AND readers:
   `internal/config/hkcu.go` default subkey, `internal/shell` appKeyRel, `cmd/shell-launcher`
   resolution). The legacy `Software\FileConverter` `Path` is now only ever READ (launcher fallback,
   last in priority after new-key Path → `FC_MAIN_EXE` → sibling `gconverter.exe`); the launcher also
   SKIPS any Path value that resolves to a `-launcher.exe` binary — closing the self-spawn loop the
   clobbered value would otherwise cause. **No code path writes or deletes the legacy app key** —
   enforced at the store guard (`assertManagedPath` refuses it even for DeleteValue) and pinned by tests.
3. **Settings-file topology is a docs/00 contract and STAYS**: XML-v4 `Settings.user.xml`/`Registry.xml`
   remain under `%LOCALAPPDATA%\FileConverter` and the embedded default asset is byte-unchanged —
   legacy presets (76-preset v4 catalog, folder hierarchies, v1–v4 key migrations) load without any
   data migration. Documented decision: the file location is shared USER DATA (contract, docs/02 § 1.1),
   not a branding surface; only registry identity separated.
4. **Un-registration migration courtesy**: `Unregister` (UI button + `--unregister-shell-extension`)
   removes the NEW tree, then deletes a pre-rebrand `shell\FileConverter` tree ONLY when every
   `command` inside references one of OUR binary base names (`gconverter.exe`,
   `gconverter-launcher.exe`, `file-converter-go.exe`, `shell-launcher.exe`); trees with foreign
   commands (legacy `FileConverter.exe`/`FileConverterExtension.dll`), mixed-ownership trees, empty
   trees, COM CLSID keys and `shellex\ContextMenuHandlers` entries are never touched. Targeted tests:
   `TestUnregisterLegacyTreeCourtesy`, `TestUnregisterCountsLegacyCourtesyAsRegistered`,
   `TestCommandReferencesOurBinary` (memStore) + planted-tree assertions in
   `TestRegistryStoreRealHKCU` (real registry, isolated `Software\gconverter-tests\run-*` root).
5. `Path` cleanup in Unregister now also recognises launcher/old-build values under the NEW key as
   ours (they were written by us), while a foreign `FileConverter.exe` value still survives
   (`TestUnregisterKeepsForeignPathValue`).

### R3. Parity surface — unchanged

All CLI flags keep their exact legacy-compatible spellings (`--register-shell-extension`,
`--unregister-shell-extension`, `--conversion-preset`, `--input-files`, `--settings`, `--version`,
`--post-install-init`, `--verbose`); exit-code chain untouched (0x10 unknown arg, 0x0D/0x0B missing
values, register/unregister wrap codes). Verbatim legacy literals kept ON PURPOSE (product parity,
not branding): "Can't load File Converter settings. …" (0x04 message), "Can't find the file converter
executable (…)", "Can't retrieve file converter registry entry.", "Shell extension {path} does not
exists.", "Configure presets...". 27 bound methods / 7 events / JSON+XML wire shapes: zero edits.
`app_test.go` and all name-pinning assertions updated to the new strings — none weakened (new
assertions ADDED: legacy-tree distinction, sweep prefix isolation, pickMainExe ordering/guards).

### R4. Gate outputs (this addendum's runs)

```text
G1 CGO_ENABLED=0:
  go build ./...            RC=0        go vet ./...  RC=0        gofmt -l .  empty
  go test -count=1 ./...    RC=0 — all 12 pkgs ok under github.com/apkgap/gconverter
G2 race re-check (CGO_ENABLED=1 + w64devkit gcc 16.2.0, PATH prepend only):
  go test -race -count=1 ./internal/shell/... ./internal/ipc/... .  → 3 pkgs ok, 0 WARNING: DATA RACE
  (production invariant re-confirmed afterwards: CGO_ENABLED=0 go build ./... RC=0)
G4 binaries (exact flags, build/bin only; old file-converter-go.exe + shell-launcher.exe DELETED):
  go build -trimpath -tags production -buildvcs=false -ldflags "-s -w -H windowsgui" -o build/bin/gconverter.exe .
  go build -trimpath -buildvcs=false -ldflags "-s -w -H windowsgui" -o build/bin/gconverter-launcher.exe ./cmd/shell-launcher
G4 smoke: gconverter.exe --version rc=0 ("GConverter v2.2 (64 bits)" + "2.2") · --bogus-flag rc=16
  both exes PE magic 0x8664, SUBSYSTEM=2 (GUI) — python header check
G5 stress: FC_QA_STRESS=1 go test -count=1 -timeout=30m ./tests/stress/  → ok 181.191s (full 550 set +
  G6 context-menu lifecycle against the real HKCU using the renamed binaries)
G3 live end-to-end (real HKCU, see R5): unregister-clean old tree rc=0 → register new tree rc=0 →
  winreg verification all-green.
Frontend: npx tsc --noEmit RC=0 · npm run build RC=0 (dist rebuilt, embedded into gconverter.exe)
Legacy `FileConverter/` untouched (read-only boundary respected; no builds/edits inside).
```

### R5. New release artifacts (supersede § 12 and A3 Gate-4 tables)

| Artifact | Size | SHA-256 |
|---|---|---|
| build/bin/gconverter.exe | **13,193,728 B (12.58 MB)** | `5dca3f1a1f19906a45ca81463bd81657d578cb2902af39396cb583534729c4ca` |
| build/bin/gconverter-launcher.exe | **3,259,392 B (3.11 MB)** | `09b289b2cc2ae459f39f5fd1d7ca5a25659f52289ecaf26abf74f2f4c55a582f` |

(vs the A3 pair: −2,560 B / +1,536 B — branding text move + the registry-separation logic; the two
binaries are functionally the race-proven build plus this addendum's identity/separation changes.)

### R6. Live registry verification outcome (machine state at close)

1. Baseline (pre-addendum, from today's FIRST registration under the old names): the three
   `HKCU\Software\Classes\{*\|Directory\|Drive}\shell\FileConverter` trees existed with commands pointing at
   `build\bin\shell-launcher.exe` / `file-converter-go.exe`, and `HKCU\Software\FileConverter` `Path` held
   **our launcher path** (the defect in action — the legacy MSI value was overwritten).
2. `build\bin\gconverter.exe --unregister-shell-extension <itself>` → rc 0. All three old trees removed by
   the courtesy rule (every command matched our binary names); class roots and unrelated vendors
   (`VSCode`, `Cursor`, `Antigravity`, `Devin` subkeys) verified untouched; `HKCU\Software\FileConverter` was
   NOT written or deleted by the app.
3. **Legacy Path restoration**: the legacy install was confirmed at
   `C:\Program Files\File Converter\FileConverter.exe` (file exists, 1,951,232 B; MSI uninstall entry
   `{108B7211-CD2B-4F28-9959-4888825EFCDA}` "File Converter" present under HKLM). The operator (this QA
   pass, via python winreg — NOT the app) restored `HKCU\Software\FileConverter` `Path` to that exe.
4. `build\bin\gconverter.exe --register-shell-extension build\bin\gconverter-launcher.exe` → rc 0 (same
   launcher-in-arg-slot shape as the original registration). Result: three `shell\GConverter` trees,
   label "GConverter", **161 subkeys each (483 total)**; `HKCU\Software\GConverter` `Path` =
   `C:\Users\akega\OneDrive\เดสก์ท็อป\code\gap-img\file-converter-go\build\bin\gconverter-launcher.exe`
   (Unicode path round-trips); old trees remain gone; the restored legacy `Path` still reads
   `C:\Program Files\File Converter\FileConverter.exe` — the register pass provably did not touch it.
   Note: with this registration shape the verbs' `ConfigurePresets` command targets the launcher with
   `--settings` exactly as it did pre-rebrand; launcher→GUI resolution self-heals via the sibling
   `gconverter.exe` fallback because `pickMainExe` now refuses launcher-typed Path values.
5. Leftover `file-converter-input-list*.txt` / `Diagnostics*` artefacts from the old-named runs in
   `%TEMP%` / `%LOCALAPPDATA%\FileConverter` are historical data, intentionally not swept (the new
   sweeper matches only `gconverter-input-list*`; settings folder is the shared v4 contract).


---

## Perf addendum: A/B vs the ORIGINAL + B1/B2 speed-ups (2026-11-29)

**This section supersedes § 7 G4 pool labelling and § 12/A3/R5 artifact rows for
`gconverter.exe`.** Full methodology, raw tables and honesty notes:
**`documentation/reports/PERF_AB_REPORT.md`** · harness `tests/perf/` (FC_AB=1-gated) · runner `scripts/ab-bench.ps1`.

### P1. Two latent defects found by the real-A/B harness (fixed + regression-tested)

- **C-1 (P1 compat):** `app_upgrade.go` wrote `LastUpdateCheckDate` into the SHARED
  `%LOCALAPPDATA%\FileConverter\Registry.xml` as RFC3339; the installed original app reads it with
  `Registry.GetValue<long>`, throws, and its `Debug.LogError` modal dialog blocked every conversion.
  Fix: write the legacy .NET FILETIME integer text (`config.FormatFileTime`), tolerant read
  (FILETIME first, RFC3339 fallback for values already written). Test: `TestRegistryCheckDateLegacyFileTimeCompat`.
- **C-2 (pool honoring):** the engine computed the pool in `New()` BEFORE `OnStartup()` loaded
  settings, so `MaximumNumberOfSimultaneousConversions` was silently ignored in the shipped exe —
  every historical "pool=2" label in this report (§ 7) actually measured **pool≈14 (NumCPU/2)**.
  Fix: pool resolves in `Start()` (legacy ctor-after-Load parity). Test: `TestPoolResolvedAtStartNotNew`
  (fails pre-fix: 6/6 jobs ran with setting pool=1; passes post-fix).

### P2. B1 batch-fan (WebP/AVIF): one ffmpeg per ≤25-file chunk

New optional interface `converter.BatchConverter` (`internal/converter/batch.go`, `native_batch.go`) +
engine grouping (`internal/engine/batch_fan.go`): slot accounting = one live group per pool slot,
group size balanced across free slots (measured: greedy full-cap groups starved lane #2 at pool=2,
0.81× — balancing fixed it), chunked ≤25 files / <7000 chars, explicit `-map i:v` per output,
per-file completion = output exists + decodes, per-file fallback to the exact single command,
cancel kills the shared process and routes through the existing
`onConversionFailed → deleteOutputs` path. Kill switches: `GCONVERTER_NO_BATCH_FAN=1`,
`GCONVERTER_BATCH_MAX_FILES=N` (also `Options.BatchFanDisabled` / `BatchMaxFiles`). `internal/domain`
untouched. Tests: golden 3-file command + argv round-trip, chunk limits (25/7000/order),
batch-key rules, real-ffmpeg corrupt-input isolation + cancel semantics + no-intermediate-leak
(`batch_test.go`, `batch_smoke_test.go`), engine grouping/slots/cancel/error/kill-switch tests
(`batch_fan_test.go`).

### P3. B2 pipeline tuning

- `sync.Pool` RGBA scratch for ALL geometry primitives (`applyGeometryTracked` ownership chain;
  every primitive overwrites every pixel, foreign images never adopted — `TestApplyGeometryTrackedPoolOwnership`).
- `debug.SetGCPercent(400)` while ≥100 jobs are pending, reverted at drain (`gc_boost.go`,
  `TestGCBoostOnLargeBatch/SmallQueueUnchanged`).
- **Profile finding:** the ffmpeg-staging intermediate PNG was written at `png.BestCompression`
  (hundreds of ms CPU/frame, invisible file). Now `png.BestSpeed` via `writePNGLevel`; user-visible
  `To Png` keeps `BestCompression`. **Byte-identity proof:** same 24-file dataset encoded via
  batch path, classic path and the pre-session exe — all 24 WebP SHA-256 sets identical.

### P4. Gates on the FINAL build

```text
CGO_ENABLED=0: go build ./... RC=0 · go vet ./... RC=0 · go test -count=1 ./... RC=0 (15 pkgs)
-race (CGO=1 + w64devkit gcc 16.2.0, per-command PATH): -race -count=2 ./internal/engine/
  ./internal/converter/ ./ → all ok, 0 WARNING: DATA RACE
FC_QA_STRESS=1 go test -timeout=40m ./tests/stress/ (final exe 9a8ba822…):
  2A To Webp 550/550 @ 42.2 s = 13.0 img/s (true pool=2, batch ON), integrity 100% (dims+RIFF+ts)
  2A Scale25 550/550 @ 12.1 s = 45.4 · Rotate 550/550 @ 26.1 s = 21.0 · 2B storm 550/550 collisions=0
  2C cancel: done=400 running=100 (batch groups, pool 8) → all ffmpeg children dead 443 ms,
     zero partial outputs, drain announced same tick · 2D _TEMP+archive 50/50 clean
  G6 context-menu: ENV-BLOCKED (user's live shell\GConverter trees exist; the test refuses a
     dirty baseline by design) — lifecycle proven unchanged in § R6; not a code regression.
user Settings.user.xml SHA F8AA052D…E0DE0B7 identical before/after every original-side run (asserted).
legacy ../FileConverter/ still read-only-untouched; no commits made.
```

### P5. Final artifacts (supersede R5 for gconverter.exe)

| Artifact | Size | SHA-256 |
|---|---|---|
| build/bin/gconverter.exe | **13,739,008 B (13.11 MB)** | `9a8ba8224c91822ab27a2dabdc720c1790c118c16f0e5483f8583fbf442f2257` |
| build/bin/gconverter-launcher.exe | 3,293,184 B (3.14 MB) | `3226c60e7e2e9627ff8341c9a66cb2855e3270ed2e0def394352ea61a029a412` (unchanged) |
| build/ab-pre/gconverter.exe (pre-session baseline kept for A/B) | 13,649,920 B | `9ef16a419f7cadc5…` (see results JSON) |

### P6. Headline A/B numbers (550 files, median of 2, idle machine, byte-identical ffmpeg)

| Workload | ORIGINAL (pool=2) | GConverter pre-session | GConverter final (pool=2) | GConverter final (pool=28) |
|---|---|---|---|---|
| To Webp img/s | 10.15 | 20.1 (implicit pool 14) / 3.91 at true 2 | **16.92 (1.67× equal-pool win)** | 49.1 (4.8×); nobatch 46.7 @ 1.5 GB |
| Scale 25%→Jpg img/s | 13.18 | ~45 (ambient) | **103.7 (7.9×, less RAM)** | 283 (21.5×) |

Honest losses remaining: absolute RAM (412 MB original vs 1.28–2.1 GB ours incl. webview on webp;
batch-fan at pool=28 peaks 8.9 GB — use batch-off or `GCONVERTER_BATCH_MAX_FILES=12` → 4.8 GB at
52.1 img/s), and the declared xcf/RAW/heic/svg codec gap.
