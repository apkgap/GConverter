# PHASE 1.5: Ruthless Anti-Laziness Audit & Master Blueprint Reduction

> **Usage**: Run this prompt AFTER Phase 1 finishes generating `./docs/01_CONVERSION_ENGINE_SPEC.md`, `./docs/02_SHELL_CLI_CONFIG_SPEC.md`, and `./docs/03_UI_UX_STATE_SPEC.md`.
> **Role**: Hostile Principal Architect & Spec Auditor (Map-Reduce Consolidator).
> **Prerequisite**: Read `documentation/development/AGENTS.md` and `documentation/development/CRUSH.md` first.

---

## 🎯 Mission Objective

AI agents in Phase 1 frequently cut corners—summarizing lookup tables in prose, skipping presets in `Settings.default.xml`, hand-waving XML v1–v4 migrations, or leaving subtle mismatches between backend events and frontend state.

Your job has **3 mandatory stages**:
1. **AUDIT**: Forensically inspect `./docs/01_*.md`, `./docs/02_*.md`, and `./docs/03_*.md` against the real C# files in `../FileConverter` to catch every abbreviation, missing edge case, or inaccurate formula.
2. **FORCE-FIX**: Re-read the exact C# source files in `../FileConverter` and rewrite/expand every deficient section inside `./docs/01_*.md`–`./docs/03_*.md` until 100% concrete.
3. **REDUCE**: Synthesize all 3 specs into `documentation/specifications/00_MASTER_BLUEPRINT_GO_WAILS.md` (the single source of truth contract for Phase 2 builders) and `documentation/reports/AUDIT_REPORT.md`.

---

## 🔍 Stage 1: Mandatory Forensic Audit Checklist

Run automated shell/search checks AND manual code cross-checks against `../FileConverter` for **every item below**:

### Check A — Automated Lazy-Token Scan
Scan `./docs/*.md` for lazy or hand-wavy language:
- Patterns: `\.\.\.`, `\betc\.`, `and so on`, `similar to`, `omitted`, `TODO`, `TBD`, `FIXME`, `placeholder`, `for brevity`, `อื่นๆ`, `ฯลฯ`, `ทำนองเดียวกัน`, `ละไว้`.
- Every hit that hides real specification details is a **CRITICAL DEFECT** and must be expanded in full.

### Check B — 100% Count & Coverage Verification Against C# Source
Cross-verify `./docs/` against `../FileConverter`:
1. **`OutputType` Coverage (`OutputType.cs`)**:
   - Are ALL **17** active output types (`Aac`, `Avi`, `Avif`, `Flac`, `Gif`, `Ico`, `Jpg`, `Mkv`, `Mp3`, `Mp4`, `Ogg`, `Ogv`, `Pdf`, `Png`, `Wav`, `Webm`, `Webp`) documented with:
     - Exact default settings (`ConversionPreset.InitializeDefaultSettings`)?
     - Exact converter backend (`FFMPEG`, `ImageMagick`, `Gif`, `Ico`, `Office`, `ExtractCDA`)?
     - Exact CLI flags / API calls?
2. **`CompatibleInputExtensions` Coverage (`Helpers.cs`)**:
   - Count every extension in `Helpers.CompatibleInputExtensions` (and `GetExtensionCategory`, including `"xcf"` in `GetExtensionCategory` vs `CompatibleInputExtensions`—did Phase 1 catch that discrepancy?!). Verify every single extension is listed!
3. **`Settings.default.xml` Preset Completeness**:
   - Count `<ConversionPreset ` tags in `../FileConverter/Application/FileConverter/Settings.default.xml` and compare against the catalog table in `docs/02_SHELL_CLI_CONFIG_SPEC.md`.
   - If `docs/02` listed "sample presets" instead of **every single preset**, FAIL it and extract all of them!
4. **Exact Mathematical Converters (`ConversionJob_FFMPEG.Converters.cs`)**:
   - Open `../FileConverter/Application/FileConverter/ConversionJobs/ConversionJob_FFMPEG.Converters.cs` directly and verify `docs/01` contains the **exact** arithmetic formulas / lookup arrays / clamping bounds for:
     - `AACBitrateToQualityIndex`
     - `MP3VBRBitrateToQualityIndex`
     - `OGGVorbisBitrateToQualityIndex` (or Vorbis `-qscale:a` mapping)
     - `MPEG4QualityToQualityIndex`
     - `JPGQualityToQualityIndex`
     - H.264 / H.265 / VP9 / Theora quality & hardware acceleration (`Off`, `CUDA` NVENC, `AMF`) argument builders
     - `ComputeTransformArgs` (exact `transpose` values for 90°, 180°, 270° and `scale=trunc(...)` even-dimension rounding for YUV420p!)
5. **ImageMagick & PDF Subtle Edge Cases (`ConversionJob_ImageMagick.cs`, `ConversionJob_Ico.cs`)**:
   - Did `docs/01` capture:
     - Sign inversion `image.Rotate(-rotateAngleInDegrees)` (counter-clockwise)?
     - Explicit `MagickFormat` hints for `.avif`, `.cr2`, `.dng`, and `FrameIndex = 0` for `.gif`?
     - Power-of-2 clamping using `min(Width, Height)` down to `2^n` square `size x size`?
     - Multi-page PDF page counting (`Density(1,1)` pre-read) + `200 * scaleFactor` DPI rasterization + `(n:i)` / `(n:c)` output filename indexing?
     - Multi-resolution `.ico` directory frames in `ConversionJob_Ico.cs`?
6. **Template Engine & File Safety Edge Cases (`PathHelpers.cs`, `ConversionJob.cs`)**:
   - Did `docs/02` capture `(d0)`..`(dN)` reverse directory indexing (`directories.Length - index - 1`), `(d:format)` `/`->`-` and `:`->`'` replacement, `GenerateUniquePath` `" (2)"` starting at index `2`, and `_TEMP` input renaming when `outputPath == inputPath` with `Delete`/`MoveInArchiveFolder`?
7. **XML Migrations & Shell Multi-Select Rule (`SettingsService.Migration.cs`, `FileConverterExtension.cs`)**:
   - Did `docs/02` document every version step (`v1 -> v2 -> v3 -> v4`) in `SettingsService.Migration.cs`?
   - Did `docs/02` document `ExtensionRefCount == extensionCache.Count` (presets shown for union of selected extensions, enabled only for intersection) and `MaximumProcessArgumentsLength = 8000` -> `--input-files` temp file handoff?
8. **UI Slider Ranges & ETA Math (`EncodingQualitySliderControl`, `ConversionJobToEstimatedRemainingDuration`)**:
   - Open `EncodingQualitySliderControl.xaml.cs` and `ConversionJobToEstimatedRemainingDuration.cs` and verify `docs/03` has the exact slider scales, labels, and ETA calculation thresholds—not approximations!

---

## 🛠️ Stage 2: Mandatory In-Place Remediation

For **every** omission, discrepancy, or vague description discovered in Stage 1:
1. Read the corresponding C# file in `../FileConverter` in full.
2. Edit `./docs/01_CONVERSION_ENGINE_SPEC.md`, `./docs/02_SHELL_CLI_CONFIG_SPEC.md`, or `./docs/03_UI_UX_STATE_SPEC.md` directly to replace vague prose with exact tables, formulas, state diagrams, and edge-case rules.
3. Do NOT proceed to Stage 3 until all 3 spec files pass Check A and Check B with **zero** remaining gaps.

---

## 📐 Stage 3: Map-Reduce Synthesis (`documentation/specifications/00_MASTER_BLUEPRINT_GO_WAILS.md` & `documentation/reports/AUDIT_REPORT.md`)

Create two final artifacts in `./docs/`:

### 1. `documentation/specifications/00_MASTER_BLUEPRINT_GO_WAILS.md` — Locked Phase 2 Implementation Contract
Must define **exact, copy-paste-ready contracts** so 4 parallel Phase 2 builders compile together on the first try without naming mismatches:
1. **Exact Repository Directory Layout**:
   ```text
   file-converter-go/
   ├── main.go
   ├── app.go
   ├── wails.json
   ├── go.mod
   ├── assets/
   │   └── Settings.default.xml        # Embedded via //go:embed
   ├── cmd/
   │   └── shell-launcher/main.go      # Ultra-fast native context-menu helper (<5ms startup)
   ├── internal/
   │   ├── domain/                     # Pure types: OutputType, Job, Preset, Settings, Events
   │   ├── config/                     # XML v4 serde, v1-v4 migrations, Registry, user settings
   │   ├── pathutil/                   # Filename template engine, unique path, UTF-8/long paths
   │   ├── diagnostics/                # Structured ring-buffer + file logger + Wails log emitter
   │   ├── converter/                  # FFmpeg, ImageMagick, GIF, ICO, Office, CDA adapters
   │   ├── engine/                     # Worker pool, Job lifecycle, _TEMP dance, timestamps, cancel
   │   ├── clipboard/                  # Windows CF_HDROP file drop-list clipboard writer
   │   ├── ipc/                        # Single-instance Named Pipe + 150ms batch coalescer
   │   └── shell/                      # Windows 10/11 context menu & registry installer/uninstaller
   ├── frontend/
   │   ├── package.json
   │   └── src/
   │       ├── types/                  # Strict TS mirrors of internal/domain
   │       ├── stores/                 # Batched/throttled queue store + settings store
   │       ├── views/                  # QueueView (virtualized), SettingsView, DiagnosticsView, HelpView
   │       ├── components/             # PresetTree, QualitySlider, ExtensionMatrix, AutoExitBanner
   │       └── i18n/                   # EN + TH + legacy locale dictionaries
   └── tests/
       └── stress/                     # 500+ image generator & integration test suite
   ```
2. **Exact Go Shared Types (`internal/domain`)**:
   - Complete Go type definitions (`OutputType`, `ConversionState`, `InputPostAction`, `HardwareAccelMode`, `ConversionPreset`, `Settings`, `ConversionJobDTO`, `BatchProgressDTO`, `CLIOptions`) with exact `json:"..."` and `xml:"..."` struct tags.
3. **Exact Wails Bound Methods (`App` struct in `app.go`) & Event Bus Contract**:
   - Every Go method signature exposed to React (e.g., `GetJobs()`, `CancelJob(id string)`, `CancelAllJobs()`, `CancelAutoExit()`, `GetSettings()`, `SaveSettings(s Settings)`, `ImportPresets(path string)`, `ExportPresets(path string, names []string)`, `PreviewOutputPath(...)`, `RegisterContextMenu()`, `UnregisterContextMenu()`, `GetDiagnosticsLogs()`).
   - Every Wails event name + payload schema (`jobs:batch-updated` throttled at 10–15 Hz for 500+ file performance, `queue:summary`, `app:auto-exit-countdown`, `app:navigate`, `diagnostics:entry`).
4. **Windows Process & 500-File Concurrency Design**:
   - Exact sequence diagram showing: Explorer right-click on 500 images -> `shell-launcher` / `--input-files` / Wails `OnSecondInstanceLaunch` -> 150ms batch coalescer -> `engine.EnqueueBatch` -> bounded worker pool (`CREATE_NO_WINDOW`, `CommandContext`, Job Object kill-on-close) -> batched `jobs:batch-updated` events -> `@tanstack/react-virtual` 60 FPS UI.

### 2. `documentation/reports/AUDIT_REPORT.md` — Proof of Audit
- Itemized log of every gap/shortcut caught in `docs/01`–`03`, exact C# file+line consulted, and confirmation of how each was fixed, ending with a signed verification table showing **0 unresolved omissions**.
