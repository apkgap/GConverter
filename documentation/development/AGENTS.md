# AGENTS.md — Master Engineering Rules & Zero-Laziness Mandate

> **Applies to**: All AI Coding Agents & Orchestrators (Crush CLI, OpenAI Codex CLI, Claude Code, Cursor, Windsurf, Antigravity, and Swarm Subagents).
> **Project**: `file-converter-go` — Full-parity modernization of **File Converter v2.2.0** (`Tichau/FileConverter`) into **Go + Wails v2 + React (TypeScript) + Windows Shell Integration**.

---

## 1. Workspace Topology & Read-Only Boundary

- **Target Project Root (`./`)**: This directory (`file-converter-go/`). All generated architecture specs (`./documentation/specifications/`), Go backend packages (`./internal/`, `./cmd/`), Wails frontend (`./frontend/`), tests, and build scripts belong here.
- **Legacy Reference Repository (`../FileConverter`)**: Forked C# `.NET / WPF / SharpShell / Magick.NET / FFmpeg` codebase (`https://github.com/apkgap/FileConverter`).
  - **STRICTLY READ-ONLY**: NEVER edit, format, delete, build, or commit anything inside `../FileConverter`.
  - **Relative Path Rule**: Always reference the legacy repository via relative paths (`../FileConverter/...`) rather than hardcoded absolute user paths, ensuring Unicode/OneDrive directory names on Windows never break shell commands.

---

## 2. ZERO-LAZINESS & ANTI-SLOP MANDATE (กฎเหล็กห้าม AI มักง่ายเด็ดขาด)

Every agent working in this repository operates under **Zero Tolerance for Laziness, Truncation, or Hallucinated Shortcuts**. Any output violating the rules below is considered a **failed build** and must be rewritten immediately:

### 2.1 Strictly Forbidden Patterns (ห้ามปรากฏในทั้ง `documentation/` และ Source Code)
1. **No Truncation Comments or Ellipses**:
   - FORBIDDEN: `// ...`, `// ... rest of code`, `// TODO`, `// FIXME`, `// implement later`, `/* same as above */`, `... (omitted for brevity)`, `etc.`, `and so on`, `ฯลฯ`, `ทำนองเดียวกัน`, `ละไว้ในฐานที่เข้าใจ`.
2. **No Partial Format Coverage**:
   - Legacy File Converter supports **17 `OutputType`s** (`Aac`, `Avi`, `Avif`, `Flac`, `Gif`, `Ico`, `Jpg`, `Mkv`, `Mp3`, `Mp4`, `Ogg`, `Ogv`, `Pdf`, `Png`, `Wav`, `Webm`, `Webp`) and **61+ `CompatibleInputExtensions`** across 6 categories (`Audio`, `Video`, `Image`, `Animated Image`, `Document`, `Misc`).
   - NEVER implement "3 example formats (JPG, PNG, MP4) as a proof-of-concept" and leave the rest out. Implement **100% of supported formats, presets, and settings keys**.
3. **No Fake Progress, Mock Timers, or Stub Handlers**:
   - FORBIDDEN: `time.Sleep(...)` pretending to convert files, hardcoded `progress = 50`, empty Wails methods returning `nil` without executing real work, or UI buttons with `onClick={() => console.log('todo')}`.
4. **No Guessing Legacy Formulas**:
   - Every quality slider mapping, bitrate-to-qscale formula, rotation sign (`-rotateAngleInDegrees` in ImageMagick vs `transpose` in FFmpeg), DPI calculation (`200 * scaleFactor` for PDF), and filename template token MUST match the exact logic in `../FileConverter`—verified line-by-line, never approximated from memory.

---

## 3. Non-Negotiable Architecture & Parity Requirements

### 3.1 Tech Stack Lock
- **Backend**: Go `1.22+` (`module github.com/apkgap/file-converter-go`), idiomatic `context.Context`, structured concurrency (`sync`, `errgroup`, bounded worker semaphores), standard `encoding/xml` + `encoding/json`, `golang.org/x/sys/windows`.
- **Desktop Framework**: **Wails v2 (`v2.9+`)** with WebView2 runtime (`options.SingleInstanceLock` enabled for multi-invocation coalescing). Do **NOT** mix Wails v3 alpha APIs with Wails v2.
- **Frontend**: React 18+ with **strict TypeScript** (`strict: true`, zero `any`), Vite, Tailwind CSS, Zustand (or clean reactive store), and **virtualized list rendering** (`@tanstack/react-virtual` or windowed viewport) capable of rendering **500–5,000 queued conversion jobs at 60 FPS**.
- **Media & Document Engines**:
  - Video / Audio / Animated GIF (2-pass `palettegen` + `paletteuse`): `ffmpeg.exe` invoked via `os/exec.CommandContext` with real-time `-progress pipe:1` + `stderr` duration parsing.
  - Static Images / RAW / PSD / SVG / Multi-page PDF / ICO: Portable `magick.exe` (ImageMagick 7 CLI + Ghostscript for PDF rasterization) and/or pure-Go fast-path decoders where lossless parity holds, abstracted behind a clean `Converter` interface.
  - Office Documents (`doc`, `docx`, `odt`, `xls`, `xlsx`, `ods`, `ppt`, `pptx`, `odp`): Clean Windows COM automation / LibreOffice headless fallback adapter -> PDF -> Image chain matching `ConversionJob_Office.cs`.

### 3.2 Critical Windows Engineering Rules (บังคับใช้ทุกไฟล์บน Windows)
1. **Zero Console Window Flashing (`CREATE_NO_WINDOW`)**:
   - Every external process (`ffmpeg.exe`, `magick.exe`, `gswin64c.exe`, `reg.exe`, Office helpers) spawned on Windows MUST set:
     ```go
     cmd.SysProcAttr = &syscall.SysProcAttr{
         HideWindow:    true,
         CreationFlags: 0x08000000, // CREATE_NO_WINDOW
     }
     ```
   - Converting 500 images MUST NEVER pop up 500 black console windows.
2. **8,000-Character CLI Overflow & Single-Instance Batch Coalescing**:
   - Windows Explorer & `CreateProcessW` fail or split invocations when right-clicking **500+ files** (`MaximumProcessArgumentsLength = 8000` in legacy `FileConverterExtension.cs`).
   - Must support BOTH:
     - `--conversion-preset "<PresetFullName>" --input-files "<TempUtf8FileList.txt>"` (with automatic temp-file cleanup after ingestion).
     - Single-instance IPC forwarding (`options.SingleInstanceLock` / Windows Named Pipe `\\.\pipe\FileConverterGoIPC`) with a batch coalescing window so selecting 500+ files in Windows 10/11 Explorer opens **one** window and appends all 500+ jobs into **one** unified worker queue.
3. **Unicode & Long Path Safety**:
   - Every file operation, CLI parser, temp list file, and subprocess invocation must preserve UTF-8 paths (Thai characters `ภาษาไทย`, CJK, emojis, spaces, parentheses `(1)`, UNC paths `\\server\share\...`).
4. **File Lifecycle & Data Safety**:
   - Never overwrite the input file directly during conversion: if `outputPath == inputPath` and post-conversion action is `Delete` or `MoveInArchiveFolder`, rename input to `<name>_TEMP.<ext>` first (exact parity with `ConversionJob.cs` lines 256–267).
   - On conversion failure or user cancellation: kill the child process immediately, wait for file handle release, and delete any partial output files (`OnConversionFailed`).
   - On conversion success: clone original UTC timestamps (`CreationTime`, `LastAccessTime`, `LastWriteTime`) to all generated output files (`ChangeOutputFileTimestampToMatchOriginal`), then execute `InputPostConversionAction` (`None`, `MoveInArchiveFolder`, `Delete`), and optionally copy output files to Windows Clipboard (`CF_HDROP` drop list) when `CopyFilesInClipboardAfterConversion` is enabled.
5. **XML Settings v4 Backward Compatibility**:
   - Must read and write `Settings.default.xml` and `%LOCALAPPDATA%\FileConverter\Settings.user.xml` (`SerializationVersion="4"`), including preset folder hierarchies (`FolderA/FolderB/PresetName`), legacy key migrations (`v1`–`v4`, `Bitrate` -> `AudioBitrate`, `Encoding` -> `AudioEncodingMode`), and `PresetSamples/*.xml` import/export.

---

## 4. Phase Gate & Verification Protocol

No phase is complete until its hard verification commands pass with zero errors:

1. **Anti-Slop Grep Check**:
   - Scan modified files for `TODO`, `FIXME`, `not implemented`, `... rest`, `omitted` — must return **0 matches** (excluding legitimate test assertions).
2. **Backend Gate**:
   - `go vet ./...`
   - `go build ./...`
   - `go test -race -count=1 ./...`
3. **Frontend Gate**:
   - `cd frontend && npx tsc --noEmit && npm run build`
4. **Desktop Binary & Stress Gate (Phase 3)**:
   - `wails build -clean -platform windows/amd64` produces a working GUI `.exe` (`-H windowsgui`).
   - 500+ image batch conversion completes with 100% file integrity, bounded RAM, zero console flashes, and clean context-menu registration/unregistration.
