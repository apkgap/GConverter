# PHASE 3: Integration QA, 500+ Image Stress Benchmark, Windows Context Menu & `.exe` Packaging

> **Usage**: Run this prompt AFTER Phase 2 completes and compiles cleanly.
> **Role**: Principal Windows QA, Performance & Release Engineer.
> **Prerequisite**: Read `documentation/development/AGENTS.md`, `documentation/development/CRUSH.md`, and `documentation/specifications/00_MASTER_BLUEPRINT_GO_WAILS.md`.

---

## 🎯 Mission Objective

Prove—through **real automated execution on Windows**, NOT theoretical code inspection—that the new Go + Wails + React File Converter passes four hard production release gates:
1. **Zero-Laziness & Unit Test Gate**
2. **500+ Image Batch Stress Test** (CLI `--input-files` overflow + IPC burst coalescing + Thai Unicode paths + mid-batch Cancel + RAM/process leak checks)
3. **Windows Right-Click Context Menu End-to-End Verification** (Registry installation, preset cascade submenus, launcher execution, clean uninstallation)
4. **Standalone Production `.exe` Build & Portable/Installer Packaging**

If ANY test fails, **diagnose the root cause, fix the production code directly, and re-run verification until 100% green**.

---

## 🧪 Gate 1: Anti-Slop Audit, Static Analysis & Race-Detector Suite

Execute and verify zero errors:
1. **Forbidden Lazy-Code Audit**:
   - Search all `.go`, `.ts`, `.tsx` files (excluding `*_test.go`) for `TODO`, `FIXME`, `panic("not implemented")`, `time.Sleep` inside converters, or unhandled errors `_ = cmd.Run()`. Fix every violation found.
2. **Compiler & Race Detector**:
   ```powershell
   [Console]::OutputEncoding = [System.Text.Encoding]::UTF8
   go vet ./...
   go test -v -race -count=1 ./...
   cd frontend; npx tsc --noEmit; npm run build; cd ..
   ```

---

## 🔥 Gate 2: Real 500+ Image Batch Conversion Stress & Leak Benchmark

Write and run an automated Go/PowerShell stress harness in `./tests/stress/stress_500_test.go` (plus CLI benchmark runner `./scripts/run-stress-500.ps1`) that executes **real conversions** (do NOT mock `magick.exe` / `ffmpeg.exe` if available; if a middleware binary is missing in PATH, automatically copy/wire from `../FileConverter/Middleware/` or portable tool cache and verify!).

### Mandatory Stress Scenarios:
1. **Dataset Generation (550 Diverse Images)**:
   - Programmatically generate **550 valid source images** in a temporary directory containing spaces, parentheses, and Thai Unicode characters (e.g., `<TempDir>\ทดสอบแปลงไฟล์ 550 รูป (Batch)\รูปที่_0001 (ต้นฉบับ).png`):
     - Mix of `PNG` (with alpha transparency), `JPG`, `BMP`, `GIF`, `WEBP` across varying dimensions (`640x480`, `1920x1080`, `2560x1440`, odd dimensions like `1023x769` to test YUV/scale rounding).
   - Set known historical UTC timestamps (e.g., `2023-05-15T10:30:00Z`) on source files to verify timestamp cloning!
2. **Scenario 2A — 8,000+ Character CLI Overflow (`--input-files`)**:
   -550 full paths easily exceed `35,000+` characters (well past Windows `8,000` / `32,767` CLI limits).
   - Invoke `shell-launcher.exe` / `file-converter-go.exe --conversion-preset "To Webp" --input-files "<list.txt>"` (and repeat for `"To Jpg"` with `ImageScale=0.5`, `ImageRotation=90`).
   - **Hard Assertions**:
     - **550 / 550** output `.webp` / `.jpg` files exist, size `> 0` bytes, and decode cleanly via Go `image.DecodeConfig` with exact expected rotated/scaled dimensions!
     - **100%** of output files preserve the exact original UTC `LastWriteTime` (`2023-05-15T10:30:00Z`)!
     - **Zero** black console windows flashed (`CREATE_NO_WINDOW` verified on every `exec.Cmd` site).
     - Temporary `--input-files` `.txt` list is automatically deleted after ingestion.
     - Measure & record **wall-clock duration**, **throughput (images/sec)**, and **peak working-set RAM (MB)**.
3. **Scenario 2B — Explorer Multi-Process Burst Coalescing (IPC Storm)**:
   - Simulate Windows Explorer invoking `shell-launcher.exe` **25 times within 100ms** (22 files per call = 550 files total).
   - Assert **only 1 main `file-converter-go.exe` instance** runs (`SingleInstanceLock` + Named Pipe coalescer) and all **550 jobs** aggregate into the single queue without dropped files or duplicate output collisions (`(2)`).
4. **Scenario 2C — Mid-Batch Cancellation & Zero Zombie Process Check**:
   - Launch a 500-image batch, trigger `CancelAll()` once ~150 jobs complete.
   - Assert:
     - Active child processes (`ffmpeg.exe` / `magick.exe`) terminate within `< 1,000ms`.
     - Zero orphan child processes remain (`Get-Process ffmpeg, magick -ErrorAction SilentlyContinue` matches pre-test baseline).
     - Zero corrupted partial output files remain for canceled jobs (`OnConversionFailed` cleanup).
5. **Scenario 2D — Post-Conversion Archive & `_TEMP` Overwrite Safety**:
   - Convert 50 `.jpg` files using `"To Jpg"` (where `outputPath` initially collides with `inputPath`!) with `InputPostConversionAction = MoveInArchiveFolder`.
   - Assert new `.jpg` files keep original filenames `(f).jpg`, original `.jpg` files sit safely inside `Conversion Archives\`, and zero `*_TEMP.jpg` files remain.

---

## 🖱️ Gate 3: Windows Right-Click Context Menu Verification

Write and run `./scripts/verify-context-menu.ps1` testing per-user (`HKCU\Software\Classes`) registration without requiring destructive system changes:
1. Run `file-converter-go.exe --register-shell-extension` (per-user `HKCU` mode).
2. Inspect Windows Registry (`HKCU:\Software\Classes\*\shell\FileConverter` and `HKCU:\Software\FileConverter`):
   - Verify root `"File Converter"` menu verb + icon path points to existing `.exe`/`.ico`.
   - Verify cascading preset subcommands & nested preset folders match `Settings.user.xml` / `Settings.default.xml`.
   - Verify `"Configure presets..."` item invokes `"<exe>" --settings`.
3. Modify a preset (create a custom folder `"My Workflow/To WebP Fast"`), save settings, and verify the Registry submenu updates dynamically.
4. Simulate invoking a registered menu command verb against a folder path containing spaces + Thai characters (`ทดสอบ คลิกขวา.png`) and confirm conversion succeeds end-to-end.
5. Run `file-converter-go.exe --unregister-shell-extension` and assert **all** created Registry keys under `HKCU:\Software\Classes` are cleanly removed (then optionally re-register if building a ready-to-use local setup, documenting exact commands for the user).

---

## 📦 Gate 4: Production `.exe` Build & Portable Release Bundle

1. **Compile Production Binaries**:
   - Build `shell-launcher.exe` with `-ldflags "-s -w -H windowsgui"` into `./build/bin/shell-launcher.exe`.
   - Build main Wails desktop app:
     ```powershell
     wails build -clean -platform windows/amd64 -webview2 download -ldflags "-s -w -H windowsgui"
     ```
   - Verify `./build/bin/file-converter-go.exe` (or `FileConverter.exe`) embeds application icon, Windows manifest, and `Settings.default.xml`.
2. **Assemble Self-Contained Release Folder (`./dist/FileConverter-Go-win64/`)**:
   - Copy `FileConverter.exe`, `shell-launcher.exe`, `documentation/licensing/LICENSE.md` (GPLv3 preserved from upstream `Tichau/FileConverter`), bundled `Middleware/` (`ffmpeg.exe`, `gs/`, `magick.exe` if present), and helper scripts `Install-ContextMenu.bat` / `Uninstall-ContextMenu.bat`.
3. **Clean-Room Smoke Test**:
   - Execute `./dist/FileConverter-Go-win64/FileConverter.exe --version` from outside the repo root and run a 10-image conversion smoke test using the packaged binary alone.

---

## 📄 Final Deliverable: `documentation/reports/QA_RELEASE_REPORT.md`

Generate `documentation/reports/QA_RELEASE_REPORT.md` containing:
- Exact pass/fail table for Gates 1, 2 (2A/2B/2C/2D), 3, and 4.
- Real measured benchmark metrics for the **550-image stress test** (total time, images/sec, CPU worker count, peak RAM MB, zero zombie processes proof).
- Built artifact paths, binary file sizes, and SHA-256 checksums.
- Quick-start instructions for installing the Windows right-click menu and running the packaged `.exe`.
