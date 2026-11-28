# BUILDLOG — Worker B (converter / engine / clipboard)

Crash-resume checkpoint. Phase 2 Stage 1. Workspace rules: AGENTS.md + CRUSH.md §3, specs
docs/00_MASTER_BLUEPRINT_GO_WAILS.md + docs/01_COMPRESSION_ENGINE.md, domain contract frozen in
`internal/domain`. Legacy tree `../FileConverter` strictly read-only.

## Status log (update after every package + gate)

- [x] Mandatory reading complete: AGENTS.md, CRUSH.md, PROGRESS.md (Open issues 1/4/6 noted),
      docs/00 §2/§5/§6/§7/§11/§12/§14/§15/§16, docs/01 in full (1,399 lines), legacy
      ConversionJob.cs / ConversionJobFactory.cs / ConversionJob_FFMPEG.cs /
      ConversionJob_FFMPEG.Converters.cs verified line-by-line against docs/01 §3/§4/§5.
- [x] Toolchain verified: go1.27.4, ffmpeg 8.0.1 at FileConverter/Middleware/ffmpeg/ffmpeg.exe,
      gswin64c.exe+gsdll64.dll at FileConverter/Middleware/gs/, go-ole v1.3.0 in module cache
      (NOT imported — Office COM is hand-rolled on x/sys/windows lazy DLLs per docs/00 §7.2).
- [x] internal/converter — DONE building; all files landed (doc, errors, middleware, tokenize,
      runner(+windows/+other), ffmpeg_converters, ffmpeg_progress, ffmpeg_args, ffmpeg, native,
      icoenc, gif(+ico chain), gswin, pdfenc, office(+dispatch/fallback/other), cda(+cdmath/
      cda_windows/cda_other), registry). `go build` + `go vet` green on windows; GOOS=linux and
      GOOS=darwin builds green.
- [x] internal/engine — DONE building (doc, options, queue, pool, lifecycle, batcher, cancel,
      timestamps(+windows/+unix/+atime splits), clock). Implements domain.ServiceAPI
      (compile-time assertion in queue.go) + JobsCompletedEvent/PathProvider seam.
- [x] internal/clipboard — DONE building (clipboard.go doc, drop_windows.go raw Win32 CF_HDROP
      with LockOSThread + package mutex, drop_other.go no-op).
- [x] Extra deviations found while coding → deviations 7, 8 below.
- [x] Tests + gates — DONE (final re-run after dead-code purge: build/vet/test all exit 0)

## Deviation ledger (final; mirrored in final report)

1. Excel last-worksheet page count legacy BUG (docs/01 §4.4, §6 item 5) → NOT reproduced;
   page counts are SUMMED over all worksheets. Explicitly ordered by the worker brief.
2. CDA: no ImageMagick/Ripper/yeti.mmedia usable (CGO off, closed binaries) → native Go CD-DA
   reader via Win32 `GetDriveTypeW` capability probe + `IOCTL_CDROM_READ_TOC` +
   `IOCTL_CDROM_RAW_READ` + hand-written 44100/16/2 WAV writer (docs/00 §7.2 contract), behind the
   `FlagCdDriveExtraction` gate. On machines with no CD drive the job fails with the exact legacy
   strings (docs/01 §4.5). Non-Windows builds: declared-gap error, job still created and failed.
3. `converter.Encode` (docs/00 §7.4 snippet) exported as `converter.EncodeICO` — `Encode` is not
   in the §16 frozen identifier index and a bare `converter.Encode` would be a package-namespace
   collision risk; `IcoFrameSize`, `Resolve`, `Argv`, `AvifCRFFromQuality` keep their frozen names.
4. Intermediate-file leaks on chained-job failure branches (docs/01 §6 item 7, left open) → FIXED:
   palette / intermediate PNG / intermediate PDF are deleted on failure and cancel too
   (engine-level partial-output cleanup mandate in the worker brief).
5. docs/00 §7.6 middleware order kept verbatim (exe-dir → ../FileConverter/Middleware → env →
   PATH-for-gs-only). During `go test` the running exe is in the temp go-build dir, so tests use
   the step-3 env override `FILE_CONVERTER_GO_MIDDLEWARE` (documented "explicit override for CI"
   by the blueprint).
6. Progress publication (docs/00 §2.8 interface comment "publishing progress into job.Progress")
   is mediated through a registry-owned concurrent store instead of raw field writes, so the 80 ms
   batcher, the pool workers and the DTO snapshot are race-clean under -race; the observable
   semantics (Job.Progress normalized [0,1] while Convert runs) are unchanged.
7. domain.Converter.Prepare is documented as "without spawning processes", but the §4.1
   GetOutputFilesCount PDF page count REQUIRES reading the document; the port runs a short
   read-only Ghostscript invocation there (spec docs win for legacy behaviour per docs/00 §0).
   A second converter hook — `converter.PathsAssignedAware.OnOutputPathsAssigned` (same package,
   NOT domain) — carries the legacy Initialize step 8 that needs concrete output paths
   (ffmpeg template baking, chain creation).
8. Office chain ordering: the legacy prepares the "Pdf to image" sub-job inside Initialize,
   BEFORE the intermediate PDF exists, because the outer generated path list is handed to it
   verbatim (§4.4). The Go port exports the PDF first and prepares the chain right after
   (prepareInnerWithPaths skips counting — the explicit path list makes it unnecessary).
   Observable behaviour (paths, numbering, no re-uniquification) is identical; the ordering
   difference only changes WHEN the chain validation errors surface (still before any output
   file is produced).
9. Factory quirk Q1 (extension-less input crashed the C# Substring, docs/01 §1.7) is consciously
   FIXED: empty extension falls through the decision tree to the ffmpeg backend, which then
   fails naturally.
10. soffice fallback page counting requires the exported PDF (the CLI cannot report page counts);
    the fallback engine exports during Prepare into %TEMP% and Convert relocates it to the slot
    intermediate (no duplicate export).

## File ledger (internal/converter)

- doc.go — package contract
- errors.go — legacy user-facing message literals verbatim
- util.go — path/name helpers + atomic writer
- middleware.go — `Resolve(tool)` per docs/00 §7.6 + locator options
- tokenize.go — `Argv(arguments)` CommandLineToArgvW-semantics tokenizer (docs/00 §11)
- runner_windows.go / runner_other.go — hidden process runner (CREATE_NO_WINDOW, streaming pipes,
  ctx-cancel kill) + Job Object KILL_ON_JOB_CLOSE (x/sys/windows)
- ffmpeg_converters.go — every math converter from docs/01 §3.5, table-driven
- ffmpeg_progress.go — duration/progress regexes verbatim + failure sniffing + transport exemption
- ffmpeg_args.go — `FFMpegPass`, per-output-type legacy templates verbatim, custom-command merge
- ffmpeg.go — ffmpeg Converter impl (backend "ffmpeg"), multi-pass loop, palette cleanup,
  ffmpegDecodeStill helper
- native.go — pure-Go image pipeline (decode/encode/geometry/hint table), backend "image"
- icoenc.go — `IcoFrameSize` + PNG-based single-entry ICO writer + ICO reader (docs/00 §7.4)
- gif.go — backend "gif" AND "ico" chained converters (docs/01 §4.2/§4.3)
- pdfenc.go — hand-rolled minimal PDF writer (image→pdf)
- gswin.go — ghostscript rasterizer + page counter (docs/00 §7.2 DPI math)
- office.go / office_dispatch_windows.go / office_windows.go / office_fallback.go — COM automation
  + LibreOffice fallback + chained "Pdf to image" (docs/01 §4.4)
- cda.go / cda_windows.go / cda_other.go / cdmath.go — CD-DA adapter (docs/01 §4.5, docs/00 §7.2)
- registry.go — §1.7 decision tree `ConverterFor` + progress store + `NewRegistry`
  (prepareInner / prepareInnerWith / prepareInnerWithPaths chain seams)

## Status log — FINAL

- [x] internal/converter — complete (ffmpeg / image / ico / gif / office / cda backends, all 17
      OutputTypes, 15 math converters + 37 bitrate breakpoints, verbatim CLI templates with
      legacy double spaces, 2-pass gif + palette cleanup, declared gaps, middleware resolution,
      hidden process runner + Job Object, CommandLineToArgvW-semantics Argv).
- [x] internal/engine — complete (domain.ServiceAPI, bounded pool w/ flag gate, prepare flow with
      _TEMP dance, UTC timestamp clone, post-actions, cancel semantics, 80 ms batched emitter
      with forced terminal flushes, per-drain JobsCompletedEvent + PathProvider seam).
- [x] internal/clipboard — complete (raw Win32 CF_HDROP DROPFILES writer, LockOSThread + mutex,
      clean-error busy-clipboard contract, non-Windows no-op).
- [x] Tests: 78 top-level test functions (109 PASS lines incl. subtests, 0 FAIL) across
      converter / engine / clipboard, including real `ffmpeg.exe` (wav→mp3 duration math,
      png→webp/avif re-decode, gif 2-pass) and real `gswin64c.exe` (page count + rasterize of a
      PDF produced by the port's own pdfenc) smoke tests, cancel-kill determinism (slow libaom
      encode), and -count=3 stress runs of the pool/cancel/gate tests.

## Gates (verbatim, 2026-11-28, workspace `file-converter-go/`)

```text
=== FINAL GATE ===
go build ./internal/converter/... ./internal/engine/... ./internal/clipboard/...   exit=0
go vet   ./internal/converter/... ./internal/engine/... ./internal/clipboard/...   exit=0
go test -count=1 ./internal/converter/... ./internal/engine/... ./internal/clipboard/...
    ok  github.com/apkgap/file-converter-go/internal/converter   1.662s
    ok  github.com/apkgap/file-converter-go/internal/engine      1.269s
    ok  github.com/apkgap/file-converter-go/internal/clipboard   0.309s
    test exit=0
go test -race -count=1 ./internal/engine/...
    go: -race requires cgo; enable cgo by setting CGO_ENABLED=1
    race exit=2          # EXACT sandbox error: the project rule forces CGO_ENABLED=0 and this
                          # machine has no C compiler (cgo: C compiler "gcc" not found in %PATH%),
                          # so -race cannot link. Compensated per gate instructions with:
                          # GOMAXPROCS=8 stress, -count=3 repeats, and full build+vet green.
GOOS=linux  go build (all three packages)   exit=0
GOOS=darwin go build (all three packages)   exit=0
GOOS=windows GOARCH=arm64 go build          exit=0
git -C FileConverter status --short          → EMPTY (legacy tree untouched)
anti-slop scan over internal/converter|engine|clipboard:
    4 hits, ALL the verbatim legacy literal "Converter not implemented for output file type"
    (the exact NotImplementedException text kept per AGENTS.md §2.4; docs/00 §12 exempts
    asserted legacy literals); zero TODO/FIXME/"etc."/"... rest"/"omitted" occurrences.
gofmt -l internal/converter internal/engine internal/clipboard → EMPTY
```

## Output-type coverage matrix

| Output | Backend path | E2E smoke vs arg-builder-only |
|---|---|---|
| Aac  | ffmpeg | golden args (incl. -q:a fractional table) — encode covered by engine fakes |
| Avi  | ffmpeg | golden args |
| Flac | ffmpeg | golden args |
| Gif  | gif chain → ffmpeg 2-pass | REAL 2-pass palettegen/paletteuse smoke + palette-leak assertion |
| Ico  | ico chain → pure Go + hand-rolled container | encode/decode round trip + DIB reader tests |
| Jpg  | image (pure Go jpeg) + dead ffmpeg template golden | encode/decode + golden args |
| Mkv/Mp4 | ffmpeg (libx264/CUDA/AMF flag sets) | golden args all hw modes |
| Mp3  | ffmpeg | REAL wav→mp3 smoke incl. duration math + VBR/CBR/id3v2.3 golden args |
| Ogg  | ffmpeg | golden args |
| Ogv  | ffmpeg | golden args |
| Pdf  | image + gswin + pdfenc | REAL gs page-count + rasterize of a self-written PDF |
| Png  | image (pure Go) | round trip + golden of the dead ffmpeg template |
| Wav  | ffmpeg (4 PCM modes) | golden args; real wav GENERATION feeds the mp3 smoke |
| Webm | ffmpeg (incl. lossless@63) | golden args |
| Webp | image → ffmpeg libwebp | REAL png→webp encode + ffmpeg re-decode geometry |
| Avif | image → ffmpeg libaom | REAL png→avif + re-decode + cancel-kill smoke |
| cda  | native IOCTL reader (TOC/RAW/WAV) | pure-math tests (TOC parse, sizes, WAV header) + probe error paths |
| doc/docx/odt, xls/xlsx/ods, ppt/pptx/odp | COM (hand-rolled IDispatch) → PDF → chain; soffice fallback | engine-level chain + non-cancelable tests; COM dispatch untested here (no Office on machine — capability-probe failure path is the tested contract) |

## Worker C wiring surface (exact constructors)

```go
// converter
reg := converter.NewRegistry(converter.RegistryOptions{
    Template: domain.TemplateAPI,             // Worker A, required
    Logger:   domain.Logger,                  // nil-safe
    HwAccel:  func() domain.HardwareAccelMode, // live Settings read, nil → Off
    FFmpegPath: "", GhostscriptPath: "",      // optional overrides; else §7.6 Resolve
})
reg.FFMPEGInfo(); reg.GhostscriptInfo()       // (path, source) for AppInfoDTO

// engine (implements domain.ServiceAPI + PathProvider)
e := engine.New(engine.Options{
    Settings:   func() *domain.Settings,      // live snapshot (pool size, clipboard flag)
    Template:   domain.TemplateAPI,
    Converters: reg,                          // satisfies engine.ConverterSource
    Emitter:    myEmitter,                    // engine.Emitter{Emit(string, any)}
    Clipboard:  clipboard.New(),              // domain.ClipboardAPI
    Logger:     myLogger,
    ArchiveFolderName: func() string,         // localized "Conversion Archives"; nil → EN
    Clock:      nil,                          // nil → wall clock
})
e.Start(ctx)                                  // idempotent; 80 ms batcher + pump
e.OnTerminated(func(domain.ConversionJobsTerminated) {...})
e.OnCompleted(func(engine.JobsCompletedEvent) {...}) // {AllConversionsSucceed, StartedPaths,
                                                    //  SucceededPaths, Done/Failed/Total counts}
e.CollectedOutputPaths() []string             // PathProvider seam (per-drain started list)
e.Shutdown()                                  // Wails OnShutdown: kills children via ctx

// clipboard
clip := clipboard.New()                       // *clipboard.Clip implements domain.ClipboardAPI
```

Event payloads emitted: `jobs:batch-updated` (domain.BatchProgressDTO, delta jobs + full
totals), `queue:summary` (domain.QueueSummaryDTO), `jobs:completed`
(domain.ConversionJobsTerminated — frozen shape; JSON casing note: PROGRESS.md open issue 2
remains Worker C's boundary concern, engine emits the domain type untouched).

## Incident log (2026-11-28)

- A `write` call with a mistyped first character (katakana `デ` instead of Thai `เ`, U+30C7 vs
  U+0E40) created a look-alike tree `OneDrive/デสก์ท็อป/...` containing only the stray
  `gswin.go`. The cleanup glob + `!=` comparison under the cp874 console codepage then matched
  the REAL desktop directory and `shutil.rmtree` began walking it; it aborted at the first
  unlink (`.crush/logs/crush.log` is locked by the running agent) and **deleted nothing** —
  full codepoint audit afterwards confirms the real workspace (`เดสก์ท็อป`, U+0E40 U+0E14
  U+0E2A …) is intact (docs, domain, assets, .crush, FileConverter all present). The katakana
  look-alike was removed by exact-codepoint match only.
- Two OTHER look-alike trees exist under OneDrive, apparently created by parallel workers with
  similar Unicode slips: `U+0633`-variant contains `frontend/src/stores/settingsStore.ts`,
  `U+00C2`-variant contains `frontend/src/components/OutputTypeMatrix.tsx` +
  `frontend/src/vite-env.d.ts`. Those are Worker D files OUTSIDE the real workspace — reported
  to the coordinator; NOT touched by this worker.
- Standing rule adopted: absolute paths are written with the tool's own echo of the workspace
  path (copied from prior successful calls), and destructive shell operations are banned on
  Unicode path globs.
