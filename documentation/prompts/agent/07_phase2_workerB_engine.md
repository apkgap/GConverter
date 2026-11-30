# 07 — Phase 2 Worker B: converter, engine, clipboard

- Agent name: `enzo-workerB-engine-converter` (write scope, 207 tool calls)
- Produced: `internal/converter` (22+8 files), `internal/engine`, `internal/clipboard`;
  real-binary smokes (ffmpeg/gs) passed

```text
You are WORKER B of the Phase 2 build swarm for file-converter-go (Go + Wails v2 port of
legacy C# "File Converter" v2.2.0). Parallel workers A (config/pathutil/diagnostics), C
(app/ipc/shell), D (frontend) run at the same time — stay strictly inside your write
scope; NEVER touch shared files.

WORKSPACE: C:/Users/akega/OneDrive/เดสก์ท็อป/code/gap-img (Thai Unicode in path — after
cd, relative paths; file tools handle absolute Unicode).

WRITE SCOPE:
- file-converter-go/internal/converter/**
- file-converter-go/internal/engine/**
- file-converter-go/internal/clipboard/**
- file-converter-go/BUILDLOG_B.md (crash-resume checkpoint, update incrementally)
Do NOT modify: docs/**, internal/domain/** (frozen contract), go.mod/go.sum, main.go/app
.go, other internal dirs, frontend/**, FileConverter/** (legacy STRICTLY READ-ONLY;
reading + its Middleware binaries for tests is allowed).

MANDATORY READING before code:
1. file-converter-go/AGENTS.md + CRUSH.md
2. file-converter-go/PROGRESS.md — "Open issues (Stage 0)" items 1, 4, 6
3. file-converter-go/docs/00_MASTER_BLUEPRINT_GO_WAILS.md IN FULL (chunked) — implement
   domain.Converter + domain.ServiceAPI + domain.ClipboardAPI EXACTLY as declared
4. file-converter-go/docs/01_COMPRESSION_ENGINE.md — YOUR primary spec: compatibility
   matrix, 81-row default settings, every ffmpeg CLI template + ALL math converters with
   exact breakpoints, ImageMagick-equivalent pipeline (pure-Go per blueprint decision —
   NO magick.exe exists), ICO reality, GIF 2-pass, Office chain, ExtractCDA, job lifecycle
   (_TEMP dance, UTC timestamps, partial cleanup), queue semantics.
Legacy cross-check (read-only): FileConverter/Application/FileConverter/ConversionJobs/*.cs.

TOOLING/ENV: mvdan/sh without grep/sed/head/wc; use file tools; python available. Deps
PRE-CACHED & PINNED: wails v2.10.2, x/sys v0.30.0, x/image v0.24.0 — NO go get @latest.
ffmpeg 8.0.1-essentials at FileConverter/Middleware/ffmpeg/ffmpeg.exe (libwebp, libaom/
avif, rubberband; NO xcf/RAW/heic/svg) and gswin64c.exe+gsdll64.dll at FileConverter/
Middleware/gs/ — tests may invoke these directly. go build/vet/test allowed.

DELIVERABLES (zero stubs/TODOs/examples; full per-type coverage for ALL 17 OutputTypes):
1. internal/converter:
   - Binary locator (docs/00 resolution order) + HiddenProcessRunner: exec.CommandContext,
     SysProcAttr{HideWindow:true, CreationFlags:0x08000000}, Windows Job Object
     KILL_ON_JOB_CLOSE via x/sys, streaming pipes with caps, ctx-cancel→immediate kill.
   - FFmpeg adapter files (split by concern): verbatim duration/progress regexes,
     multi-pass model, arg builders for Aac/Avi/Flac/Gif(palettegen+paletteuse temp
     cleanup)/Ico/Jpg/Mp3(VBR/CBR, id3v2_version 3 + write_id3v1 1)/Mkv/Mp4(libx264 + CUDA
     NVENC + AMF sets, even-dimension trunc scale, transpose table)/Ogg/Ogv/Wav(4 PCM
     depths)/Webm + EnableFFMPEGCustomCommand merge semantics + error sniffing incl.
     transport-stream exemption + "Unsupported dimensions" literal.
   - ALL math converters as exact ports: AACBitrateToQualityIndex,
     MP3VBRBitrateToQualityIndex, OGGVBRBitrateToQualityIndex, MPEG4QualityToQualityIndex,
     JPGQualityToQualityIndex, AvifCRFFromQuality=round((100−q)*63/100), ComputeTransform
     Args, ComputeAudioChannelArgs, speed→preset maps (9), metadata flags — table-driven
     with breakpoint tests (all 37 points).
   - Image pipeline per docs/00 decision: pure-Go decode/encode (image/png, jpeg, x/image
     webp/bmp/iff/tiff), PDF rasterize via gswin64c (200*scaleFactor DPI math + page
     count), format-hint table (declared gaps .cr2/.dng/.xcf/.svg/.heic), CCW rotation
     (−angle), PO2 clamp loop on min(w,h), max-size clamp, quality mapping (PNG 95),
     multi-page progress.
   - ICO: hand-rolled encoder matching docs/01 §4.2 audited reality (single-entry BI_RGB/
     32-bit, 256 cap) per docs/00 locked decision.
   - GIF: 2-pass via ffmpeg with palette temp + cleanup; image pre-convert to PNG.
   - Office: Word/Excel/PowerPoint → PDF via COM automation on Windows (no PowerShell
     string-wrapping if avoidable — blueprint says hand-rolled IDispatch on x/sys lazy
     DLLs; registry App Paths probe; soffice fallback per blueprint) → chained "Pdf to
     image" second job via ConverterFor; Excel sheet count = SUM (fix the legacy bug per
     instructions, note deviation).
   - CDA: per docs/00 §7.2 native decision (IOCTL_CDROM_READ_TOC/RAW reader + capability
     probe, legacy error strings, CdDriveExtraction flag contract).
2. internal/engine — domain.ServiceAPI: bounded pool (MaximumNumberOfSimultaneous-
   Conversions else max(1, NumCPU/2)), dynamic enqueue while running (fix the legacy
   post-prepare-drop defect per docs), job lifecycle state machine, PrepareConversion
   (compat gate — cda→video REJECTED per docs, template via injected domain.TemplateAPI
   with test fake, _TEMP rename, folders, unique), UTC timestamp trio via SetFileTime,
   post-actions (None/MoveInArchiveFolder default "Conversion Archives" injectable/Delete),
   partial-output cleanup on fail/cancel, Cancel/CancelAll via context + Job Object, CD
   flag gate, 80ms batched progress emitter + forced terminal flush, ConversionJobsTerminated
   semantics (frozen payload — do NOT invent fields; expose collected paths via your own
   event/callback types readable by Worker C without editing domain).
3. internal/clipboard — domain.ClipboardAPI: pure x/sys CF_HDROP global-memory drop list
   (OpenClipboard/EmptyClipboard/DROPFILES pFiles=20 fWide/UTF-16 double-null list/
   SetClipboardData/Close) with lockOSThread, busy-clipboard error, non-windows stub.

TESTS: ffmpeg arg golden strings for every OutputType+mode combo; all breakpoints; _TEMP +
collision via fake TemplateAPI; timestamp clone round-trip; REAL ffmpeg/gs smoke tests
(wav→mp3, png→webp/avif via bundled binaries, decode-verify; PDF page-count via gs on a
Go-generated PDF); cancel-kill leaves zero partials + no orphans; live clipboard round-trip
with clean-error contract; race-style concurrency (sandbox: -race needs cgo — if blocked
record exact error, use -count=3 + GOMAXPROCS stress).

GATES (verbatim into BUILDLOG_B.md): go build + go vet + go test -count=1 (count=3) on the
three packages; GOOS=linux cross-builds; anti-slop scan 0 (legacy verbatim UI literals
exempt — note them); git -C FileConverter status --short empty.

REPORT: file tree, gate outputs, coverage matrix, deviations (Excel SUM, CDA gap,
converter registry design), and the EXACT New* constructor surface Worker C wires + your
event payload types for jobs:completed paths.
```
