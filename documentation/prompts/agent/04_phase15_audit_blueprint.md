# 04 — Phase 1.5 hostile auditor & blueprint reducer

- Agent name: `bjorn-phase15-audit-reduce` (write scope, 303 tool calls, ~1h20m)
- Produced: `documentation/specifications/00_MASTER_BLUEPRINT_GO_WAILS.md` (2,254 lines), `documentation/reports/AUDIT_REPORT.md`,
  22 defect fixes applied in-place to docs/01–03

```text
You are the Phase 1.5 "Ruthless Anti-Laziness Auditor & Map-Reduce Consolidator" for the
project that ports the legacy C# app "File Converter" v2.2.0 to Go + Wails v2 + React.
Three reverse-engineering specs already exist. Your job has 3 mandatory stages: AUDIT,
FORCE-FIX, REDUCE.

WORKSPACE: C:/Users/akega/OneDrive/เดสก์ท็อป/code/gap-img
- Legacy C# repo (STRICTLY READ-ONLY — never edit/build/commit anything there): FileConverter/
- Go port project root: file-converter-go/
- MANDATORY FIRST READS (project rules — enforce them): file-converter-go/AGENTS.md and
  file-converter-go/CRUSH.md, and file-converter-go/prompts/02_PHASE1_5_AUDIT_REDUCE.md
  (your full brief; note the doc filenames in that prompt are OLD names — the ACTUAL
  Phase 1 files are:)
  - file-converter-go/docs/01_COMPRESSION_ENGINE.md (~1319 lines; conversion engines,
    ffmpeg/imagemagick/office/cda math, job lifecycle)
  - file-converter-go/docs/02_PRESETS_AND_FILES.md (~511 lines; XML v4 schema, 76-preset
    catalog, migrations, template engine)
  - file-converter-go/docs/03_QUEUE_AND_SYSTEM_CONTRACT.md (~769 lines; shell extension,
    CLI protocol, windows/MVVM, diagnostics, upgrade, localization, wails blueprint)

WRITE SCOPE (yours ONLY): file-converter-go/docs/** — surgical edits/expansions to docs
01–03, plus creating docs/00_MASTER_BLUEPRINT_GO_WAILS.md and docs/AUDIT_REPORT.md. Create
NOTHING else (no Go code, no frontend — those are Phase 2).

TOOLING: Use Read/Write/Edit/Grep/Glob tools (Unicode-safe). Bash is mvdan/sh without
grep/sed/head/wc; use the Grep tool for scanning instead. Toolchain facts for the
blueprint: Go 1.27.4 installed (module will declare go 1.22 per project rules), Wails v2
only, React 18 strict TS; ffmpeg 8.0.1 + Ghostscript 10.02.1 available under
FileConverter/Middleware for QA; CGO stays disabled — no CGO ImageMagick bindings.

ZERO-LAZINESS MANDATE (violations = failed build, rewrite required):
- No `TODO`, `FIXME`, `TBD`, `etc.`, `...`, "rest of code", "similar to above",
  "omitted for brevity" anywhere in your document.
- Every enum, every switch case, every formula, every regex, every CLI flag template,
  every default value must be extracted VERBATIM from the actual source, with `file:line`
  references (paths relative to FileConverter/) so a Go engineer never has to read the C#
  again.
- Completeness over brevity. Tables must have one row per actual entry, not examples.

READ IN FULL (FileConverter/Application/FileConverter/):
- OutputType.cs, InputPostConversionAction.cs, Helpers.cs, Version.cs
- ConversionPreset/ConversionPreset.cs, ConversionSettings.cs, ConversionSettingsOverride
  .cs, IConversionSettings.cs
- ConversionJobs/ConversionJob.cs, ConversionJobFactory.cs, ConversionState.cs,
  ConversionFlags.cs, VideoEncodingSpeed.cs
- ConversionJobs/ConversionJob_FFMPEG.cs AND ConversionJob_FFMPEG.Converters.cs
- ConversionJobs/ConversionJob_ImageMagick.cs, ConversionJob_Gif.cs, ConversionJob_Ico.cs,
  ConversionJob_ExtractCDA.cs
- ConversionJobs/ConversionJob_Office.cs, ConversionJob_Word.cs, ConversionJob_Excel.cs,
  ConversionJob_PowerPoint.cs
- Services/IConversionService.cs, Services/ConversionService.cs,
  Services/ConversionJobsTerminatedEventArgs.cs
- Controls/EncodingMode.cs
Also check FileConverter/Middleware/ contents (file listing only — never read binaries).

WRITE file-converter-go/docs/01_COMPRESSION_ENGINE.md with these sections (exact scope):

[sections 1–5 identical in intent to prompt 01's scope list — compatibility matrix with
xcf/asymmetry checks, InitializeDefaultSettings 81-row table, exact ffmpeg arg templates
+ EVERY math converter transcribed, ImageMagick/ICO/GIF/Office/CDA pipelines, job lifecycle
& queue concurrency — plus:]

AFTER WRITING: re-open your document, verify zero forbidden lazy strings, verify all 17
OutputTypes appear in every per-type table (count rows), and confirm you created nothing
inside FileConverter/. Return: output file path, total line count, section list, count of
presets/formulas documented, and any ambiguities you could not resolve from source.

--- ADDENDUM: STAGE 1 — FORENSIC AUDIT (do ALL of prompts/02 check A + B, cross-verifying
against real C#):
- Check A: scan docs 01–03 for lazy tokens (`...`, `etc.`, "similar to", "omitted", "for
  brevity", TODO/FIXME, ฯลฯ/ทำนองเดียวกัน/ละไว้). Every hit that hides spec content is a
  CRITICAL DEFECT and must be expanded in full.
- Check B: verify against ../FileConverter line-by-line:
  1. All 17 OutputTypes present with defaults + backend + CLI flags (docs 01).
  2. Extension coverage: every entry of Helpers.CompatibleInputExtensions AND
     GetExtensionCategory; EXPLICITLY verify the `xcf` discrepancy (present in one list but
     not the other?) — did docs/01 catch it? Count = 61+ extensions.
  3. Settings.default.xml: independently count <ConversionPreset and compare to docs/02
     catalog rows.
  4. ConversionJob_FFMPEG.Converters.cs: open it and verify EVERY arithmetic
     formula/lookup/clamp in docs/01 matches verbatim (AAC/MP3/OGG/MPEG4/JPG quality index
     converters incl. OGGVorbis vs OGGVBR naming, ComputeTransformArgs scale trunc +
     transpose table, channel args, speed mappings, metadata flags).
  5. ImageMagick/ICO edge cases: sign-inversion rotate(-angle), format hints
     (.avif/.cr2/.dng/.gif frame 0), PO2 clamp on min(w,h), Density(1,1) pre-read page
     count, 200*scaleFactor DPI, PdfSuperSamplingRatio, (n:i)/(n:c) indexing, ICO internals.
  6. PathHelpers: (dN)/(DN) index math directories.Length - index - 1, (d:format)
     '/'->'-' ':'->"'" sanitization, GenerateUniquePath " (2)" start, IsPathValid regex,
     _TEMP rename rule (ConversionJob.cs ~256-267).
  7. SettingsService.Migration.cs: verify docs/02's migration rules against every branch
     actually coded (version gates); FileConverterExtension.cs: intersection-enable rule
     ExtensionRefCount == extensionCache.Count, MaximumProcessArgumentsLength = 8000
     temp-list protocol.
  8. EncodingQualitySliderControl.xaml.cs + ConversionJobToEstimatedRemainingDuration.cs:
     exact slider scales/ticks and ETA thresholds — not approximations.
- ALSO adjudicate the Phase-1 agents' reported findings vs the brief's assumptions
  (IsExternalPreset existence, ConversionJobsTerminatedEventArgs payload, no CancelAll/Esc
  cancel, ICO job internals, cda->video rejection, CD "mutex" semantics, post-prepare jobs
  silently dropped, PathHelpers near-duplicate claim, DisplayPresetIcons no-writer, dead
  upgrade chain incl. UpgradeService null-out race, error-code reuse, per-type template
  matrices), verify each against C# and make the docs state the truth.

STAGE 2 — FORCE-FIX: for every gap/vague/inaccuracy found, re-read the exact C# file and
edit docs/01–03 in place until 100% concrete (tables, verbatim formulas, line refs). Do
not proceed to Stage 3 until zero gaps remain.

STAGE 3 — REDUCE: create two artifacts (full requirements in prompts/02 §3):
1. file-converter-go/docs/00_MASTER_BLUEPRINT_GO_WAILS.md — the LOCKED Phase-2 contract
   for 4 parallel builders: exact directory layout; COMPLETE compilable internal/domain Go
   source (enums incl. 7 text codecs, 17 setting keys + 2 legacy aliases, 63-entry category
   map + 62-entry extension list, compat matrix, Preset/Settings with exact xml/json tags,
   per-type seeding incl. Ico/Pdf empty + None error, DTOs, derived math ETA/taskbar/
   auto-exit, decoupling interfaces Converter/ServiceAPI/StoreAPI/TemplateAPI/Logger/
   ClipboardAPI/InstallerAPI/Forwarder/Clock, exit-code+error model); the 27 Wails bound
   methods + 7 events with payload schemas and throttling (jobs:batch-updated ~80ms with
   forced terminal flush, queue:summary, jobs:completed, app:auto-exit-countdown,
   app:navigate, diagnostics:entry, settings:changed); frozen wailsjs shim convention
   (../wailsjs/go/main/App + ../wailsjs/runtime/runtime behind src/lib/wails.ts); the
   500-file end-to-end sequence; image/AVIF/ICO/PDF pipeline decision (NO ImageMagick CLI:
   pure-Go + ffmpeg for WebP/AVIF incl. AvifCRFFromQuality + gs for PDF + hand-rolled
   single-entry ICO; declared xcf/RAW/heic/svg gaps); middleware resolution order;
   //go:embed assets/Settings.default.xml; i18n = locale JSON catalogs from docs/03.
2. file-converter-go/docs/AUDIT_REPORT.md — itemized defect log (every gap caught in
   docs 01–03, C# file:line consulted, remediation), recomputed verification counts, and a
   signed 0-unresolved-omissions table.

REPORT BACK: defects found per doc (count by severity), fixes applied, final line counts
of all 5 docs, recomputed verification counts, and every blueprint contract decision you
locked (interfaces, event names, pipeline choices) summarized for the coordinator.
```
