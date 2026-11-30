# PHASE 2: Parallel Production Build Swarm (Go + Wails v2 + React + Windows Shell)

> **Usage**: Execute ONLY after Phase 1.5 passes with `documentation/specifications/00_MASTER_BLUEPRINT_GO_WAILS.md` and `documentation/reports/AUDIT_REPORT.md` complete.
> **Mandatory Reading Before Coding**:
> 1. `documentation/development/AGENTS.md` (Zero-Laziness Mandate & Windows Rules)
> 2. `documentation/development/CRUSH.md` (Wails v2 API Lock, Relative Paths, File Ownership)
> 3. `documentation/specifications/00_MASTER_BLUEPRINT_GO_WAILS.md` (Shared Types, Wails Methods & Event Contract)
> 4. Your assigned detailed spec (`./docs/01_*.md`, `./docs/02_*.md`, or `./docs/03_*.md`).

---

## 🎯 Mission Objective

Implement the complete, production-ready **File Converter (Go + Wails v2 + React TypeScript)** application with **100% feature parity** with legacy File Converter v2.2.0, zero stubs, zero `TODO`s, and native capability to batch-convert **500+ files simultaneously** from the Windows right-click menu without console popups or UI lag.

---

## 🧱 Stage 0: Foundation Lock (Coordinator Runs First Before Fanning Out)

Before launching parallel workers, the Coordinator MUST initialize the shared skeleton so all workers compile against locked types:
1. Create `go.mod` (`module github.com/apkgap/file-converter-go`, Go 1.22+, `github.com/wailsapp/wails/v2`, `golang.org/x/sys`).
2. Create `wails.json` configured for `frontend` (`npm run build`, `npm run dev`).
3. Copy `../FileConverter/Application/FileConverter/Settings.default.xml` to `./assets/Settings.default.xml` (for `//go:embed`) and copy required icons from `../FileConverter/Resources/Icons/` into `./build/windows/icon.ico` and `./frontend/src/assets/icons/`.
4. Implement `./internal/domain/*.go` containing **all shared structs, enums, constants, and interfaces** exactly as specified in `documentation/specifications/00_MASTER_BLUEPRINT_GO_WAILS.md`.
5. Scaffold `./frontend/` (`package.json`, `tsconfig.json` with `strict: true`, Vite + React + TypeScript + Tailwind CSS + `@tanstack/react-virtual` + `lucide-react` + `zustand`) and `./frontend/src/types/domain.ts` mirroring `internal/domain`.
6. Verify `go build ./internal/domain/...` succeeds before spawning Workers A, B, C, and D.

---

## 🐝 Stage 1: Parallel Build Swarm (4 Non-Overlapping Workers)

### ⚙️ WORKER A: Configuration, XML v4 Compatibility & Filename Template Engine
- **Owned Directories**: `./internal/config/**`, `./internal/pathutil/**`, `./internal/diagnostics/**`
- **Reference Specs**: `documentation/specifications/00_MASTER_BLUEPRINT_GO_WAILS.md`, `./docs/02_SHELL_CLI_CONFIG_SPEC.md`
- **Deliverables**:
  1. **`internal/config`**:
     - Full XML v4 parser and serializer matching legacy `Settings.default.xml` and `%LOCALAPPDATA%\FileConverter\Settings.user.xml` byte-for-byte in structure (`SerializationVersion="4"`, `<ConversionPreset Name="Folder/Sub/Name" OutputType="...">`, `<InputTypes>`, `<Settings Key="..." Value="..." />`, `<OutputFileNameTemplate>`, `<InputPostConversionAction>`).
     - Complete `v1 -> v2 -> v3 -> v4` migration pipeline (`SettingsService.Migration.cs` parity) + legacy key remapping (`Bitrate` -> `AudioBitrate`, `Encoding` -> `AudioEncodingMode`).
     - Preset CRUD, `Merge()`, `Clean()` (stripping irrelevant settings per `OutputType`), preset XML import/export (`PresetSamples/*.xml` compatible), and `%LOCALAPPDATA%\FileConverter\Registry.xml` + `HKCU\Software\FileConverter` (`Path`, `DisplayPresetIcons`) persistence.
  2. **`internal/pathutil`**:
     - Complete `GenerateFilePathFromTemplate` implementation supporting **every** legacy token (`(p)`, `(path)`, `(f)`, `(F)`, `(filename)`, `(o)`, `(O)`, `(outputext)`, `(i)`, `(I)`, `(p:d)`, `(p:documents)`, `(p:m)`, `(p:music)`, `(p:v)`, `(p:videos)`, `(p:p)`, `(p:pictures)`, `(d0)`..`(dN)`, `(D0)`..`(DN)`, `(n:i)`, `(n:c)`, `(d:format)` with C#-to-Go date format translation + `/`->`-` and `:`->`'`).
     - Thread-safe `GenerateUniquePath(path, reservedPaths)` (`" (2)"`, `" (3)"` with mutex reservation across concurrent batch jobs so 500 parallel jobs never pick the same output filename!).
     - UTF-8 / Windows path validator & automatic parent directory creator.
  3. **`internal/diagnostics`**:
     - Thread-safe ring-buffer logger writing to `%LOCALAPPDATA%\FileConverter\Diagnostics.log` and emitting structured events to Wails UI.
  4. **Unit Tests (`*_test.go`)**:
     - Test loading the real embedded `assets/Settings.default.xml` (verify all default presets parse losslessly), round-trip save/load, v1–v3 migrations, `PresetSamples/*.xml`, and every template token + Thai Unicode filename collision.

---

### 🚀 WORKER B: Conversion Engine, Media Adapters, Timestamps & Clipboard
- **Owned Directories**: `./internal/converter/**`, `./internal/engine/**`, `./internal/clipboard/**`
- **Reference Specs**: `documentation/specifications/00_MASTER_BLUEPRINT_GO_WAILS.md`, `./docs/01_CONVERSION_ENGINE_SPEC.md`
- **Deliverables**:
  1. **`internal/converter`**:
     - Binary locator resolving bundled `ffmpeg.exe`, `magick.exe`, `gswin64c.exe` (checking executable dir, `./Middleware`, and `PATH` fallback).
     - **Windows Hidden Subprocess Runner**: `exec.CommandContext` with `SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}` (`CREATE_NO_WINDOW`) and Windows Job Object (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`) so child processes never leak even on crash.
     - **FFmpeg Adapter (`ffmpeg_*.go`)**: Complete argument builders & exact quality/bitrate math from `docs/01` for `Aac`, `Avi`, `Flac`, `Gif` (2-pass temp palette `palettegen` + `paletteuse` with guaranteed palette cleanup), `Ico`, `Jpg`, `Mkv`, `Mp3` (VBR/CBR + ID3v2.3/ID3v1), `Mp4` (H.264 + `CUDA` NVENC / `AMF` / `Off` + `VideoEncodingSpeed` + `even-dimension scale` + `transpose`), `Ogg`, `Ogv`, `Wav` (8/16/24/32-bit PCM), `Webm`, and custom FFmpeg args; real-time `-progress pipe:1` + `stderr` `Duration:` parser streaming `[0.0..1.0]` progress.
     - **ImageMagick Adapter (`imagemagick.go`)**: Multi-page PDF page counter & `200 * scaleFactor` DPI Ghostscript rasterizer; explicit format hints (`.avif`, `.cr2`, `.dng`, `.gif[0]`); `ImageScale`; counter-clockwise `-ImageRotation`; `ImageClampSizePowerOf2` (`2^n` square); `ImageMaximumSize`; PNG quality `95`, JPG/WebP/AVIF quality; multi-size `.ico` generator (`16, 32, 48, 64, 128, 256` px).
     - **Office & CDA Adapters (`office.go`, `cda.go`)**: Word/Excel/PowerPoint -> PDF -> target format pipeline (PowerShell/COM automation on Windows with LibreOffice `soffice --headless` fallback) + CDA track extraction adapter.
  2. **`internal/engine`**:
     - Bounded worker pool (`MaximumNumberOfSimultaneousConversions`, fallback `max(1, runtime.NumCPU()/2)`), dynamic batch append while running, per-job `Cancel(jobID)` and `CancelAll()`, `CdDriveExtraction` mutex gate.
     - Full `ConversionJob` lifecycle: pre-flight category compatibility check, `_TEMP` input rename when `outputPath == inputPath` and post-action is `Delete`/`MoveInArchiveFolder`, partial output cleanup on fail/cancel, Windows `SetFileTime` UTC timestamp cloning (`CreationTime`, `LastAccessTime`, `LastWriteTime`), post-conversion `MoveInArchiveFolder` / `Delete`, **100ms throttled batch progress emitter** (critical so 500 jobs don't flood WebView2 IPC with 50,000 events/sec!), and auto-exit countdown coordinator.
  3. **`internal/clipboard`**:
     - Pure Go (`golang.org/x/sys/windows`) `CF_HDROP` (`DROPFILES` UTF-16 double-null terminated global memory) implementation copying output file paths to the Windows Clipboard when `CopyFilesInClipboardAfterConversion` is true.
  4. **Unit Tests (`*_test.go`)**:
     - Test FFmpeg flag generation & quality index math across all output types, ImageMagick argument builders, worker pool cancellation, `_TEMP` dance, and timestamp preservation.

---

### 🪟 WORKER C: Wails App Host, CLI Parser, Single-Instance IPC & Windows Context Menu
- **Owned Files/Directories**: `./main.go`, `./app.go`, `./internal/ipc/**`, `./internal/shell/**`, `./cmd/shell-launcher/**`
- **Reference Specs**: `documentation/specifications/00_MASTER_BLUEPRINT_GO_WAILS.md`, `./docs/02_SHELL_CLI_CONFIG_SPEC.md`
- **Deliverables**:
  1. **CLI Parser (`internal/ipc/cli.go`)**:
     - Exact legacy CLI compatibility (`--conversion-preset`, `--input-files`, `--settings`, `--verbose`, `--version`, `--post-install-init`, `--register-shell-extension`, `--unregister-shell-extension`, positional files, 0-arg `Help` mode, hex exit codes `0x01`–`0x0F`).
     - Headless fast-exit for CLI-only flags (`--version`, `--register-shell-extension`, `--unregister-shell-extension`, `--post-install-init`) BEFORE initializing WebView2 GUI!
  2. **Single-Instance & 500+ File Batch Coalescer (`internal/ipc/coalescer.go`)**:
     - Wire Wails `options.SingleInstanceLock` (`OnSecondInstanceLaunch`) + Named Pipe listener (`\\.\pipe\FileConverterGoIPC`).
     - Implement a **150ms sliding-window batch coalescer** so if Windows Explorer fires multiple invocations for selected files, all paths merge cleanly into the active conversion session.
     - Automatically delete `--input-files` temporary list files (`file-converter-input-list*.txt`) once read.
  3. **Windows Right-Click Context Menu Integration (`internal/shell/` + `cmd/shell-launcher/`)**:
     - Per-user (`HKCU\Software\Classes\*\shell\FileConverter`) AND machine-wide (`HKLM`, when elevated) cascading context menu builder dynamically synced whenever user saves presets in Settings!
     - Supports nested preset folders (`SubCommands` / `ExtendedSubCommandsKey`), `DisplayPresetIcons` icon binding, `"Configure presets..."` command, and `cmd/shell-launcher/main.go` (a tiny `<2MB` instant-start native Go GUI-subsystem helper or COM/verb bridge that gathers multi-selected files, writes `--input-files` UTF-8 temp list if `> 7500` chars, or streams directly over `\\.\pipe\FileConverterGoIPC` to the main app!).
     - Clean uninstaller removing every registered key without touching unrelated Explorer keys.
  4. **Wails Host (`main.go`, `app.go`)**:
     - Bind all service methods defined in `documentation/specifications/00_MASTER_BLUEPRINT_GO_WAILS.md` so Worker D's React frontend connects seamlessly.

---

### 💻 WORKER D: React + TypeScript + Tailwind High-Performance Desktop UI
- **Owned Directory**: `./frontend/**`
- **Reference Specs**: `documentation/specifications/00_MASTER_BLUEPRINT_GO_WAILS.md`, `./docs/03_UI_UX_STATE_SPEC.md`
- **Deliverables**:
  1. **Virtualized Conversion Queue View (`QueueView.tsx`)**:
     - Powered by `@tanstack/react-virtual` rendering **500–5,000+ conversion jobs at locked 60 FPS** with smooth progress bars, per-job status badges (`Queued`, `Converting`, `Done`, `Failed`, `Canceled`), human-readable ETA (`ConversionJobToEstimatedRemainingDuration` parity), expandable error details, per-job Cancel button, Cancel All, Open Diagnostics, and Open Settings buttons.
     - Overall header progress bar + summary stats (`Done / Total`, throughput, failed count).
     - **Auto-Exit Countdown Banner**: Interactive countdown bar (`Exiting in 3s... Click anywhere to stay open`) calling `CancelAutoExit()` on any click, keypress, or scroll interaction.
  2. **Full Preset & Settings Studio (`SettingsView.tsx`)**:
     - Left sidebar: Hierarchical folder + preset tree (`/`-delimited `FullName`), drag-and-drop reordering & folder nesting, Add Preset, Add Folder, Duplicate, Delete, Import XML, Export XML.
     - Right editor:
       - Categorized Input Extensions matrix (`Audio`, `Video`, `Image`, `Animated Image`, `Document`, `Misc`) with tri-state category checkboxes (select/deselect whole category or individual extension pills).
       - Output Type selector dynamically rendering **100% of relevant controls** (`ConversionSettingsRelevant` parity): Audio Encoding Mode & Bitrate/Quality slider, Channels (`Auto/Mono/Stereo`), Video Quality slider, Video Encoding Speed (`UltraFast`..`VerySlow`), Scale %, Rotation (`0°/90°/180°/270°`), FPS, Enable Audio toggle, Custom FFmpeg Command toggle + args input, Image Quality slider, Clamp Power-of-2 toggle, Max Size px input, Post-Conversion Action (`None`, `Move to Archive`, `Delete`), and Output Filename Template editor with interactive token chips (`(p)`, `(f)`, `(o)`, `(d:yyyy-MM-dd)`, `(n:i)`, etc.) + live preview via `PreviewOutputPath`.
     - Global Application Settings tab: Language (`en`, `th`, + legacy locales), Max Simultaneous Conversions (`0 = Auto`..`32`), Hardware Acceleration (`Off`, `CUDA`, `AMF`), Auto-Exit toggle + delay slider (`0`–`10s`), Copy Output Files to Clipboard toggle, Context Menu `DisplayPresetIcons` toggle + one-click **"Register / Refresh Windows Right-Click Menu"** & **"Unregister Menu"** buttons with live status indicator.
  3. **Diagnostics & Help Onboarding Views (`DiagnosticsView.tsx`, `HelpView.tsx`)**:
     - Filterable live log viewer with Copy All / Export Log, plus clean visual onboarding guide (with drag-and-drop file picker fallback!) when opened directly without CLI files.

---

## ✅ Stage 2: Post-Swarm Integration & Build Gate

Once Workers A, B, C, and D complete:
1. Run `wails generate module` (or verify `frontend/wailsjs` bindings match `app.go` 1:1).
2. Run `cd frontend && npx tsc --noEmit && npm run build`.
3. Run `go vet ./... && go build ./... && go test -race -count=1 ./...`.
4. Scan `./internal`, `./cmd`, `./frontend/src`, `./main.go`, `./app.go` to confirm **zero** `TODO`, `FIXME`, stub functions, or mock data remain.
