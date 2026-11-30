# CRUSH.md — Crush CLI + Qwen-3 Coder Operational Playbook

> **Target Agent Runtime**: [Charmbracelet Crush CLI](https://github.com/charmbracelet/crush) powered by **Qwen-3 Coder** (`qwen3-coder` / `qwen3-coder-plus` / local vLLM / OpenRouter).
> **Companion File**: Always enforce all global rules in `documentation/development/AGENTS.md` alongside this file.

---

## 1. Qwen-3 Coder Anti-Truncation & Memory Discipline

Qwen-3 Coder has strong code generation capabilities, but exhibits **4 known failure modes** on large multi-file ports. You MUST actively counter every one of them:

### Failure Mode 1: Mid-File Summarization on Long Outputs (>300 lines)
- **Symptom**: Writing `// ... handle remaining OutputTypes similarly` or skipping 15 out of 25 presets in an XML/table.
- **Mandatory Countermeasure**:
  1. Never attempt to cram an entire subsystem into a single 1,500-line monolith file. Split code cleanly by concern (e.g., `converter_ffmpeg_audio.go`, `converter_ffmpeg_video.go`, `converter_ffmpeg_gif.go`, `converter_imagemagick.go`, `converter_office.go`, `converter_ico.go`).
  2. When writing exhaustive specification docs in `./docs/*.md`, write section-by-section if needed, verifying line counts and table completeness before moving to the next section.
  3. Before finishing your turn, run a self-check search on the files you just wrote to confirm zero `TODO`, `...`, or abbreviated switch cases exist.

### Failure Mode 2: Partial File Overwrites
- **Symptom**: Calling file-write tools with only the changed function, accidentally deleting the rest of the file.
- **Mandatory Countermeasure**:
  - ALWAYS read the full target file before editing.
  - Prefer targeted diff/patch edits on existing files; use full-file writes ONLY when creating a brand-new file or intentionally replacing 100% of its complete contents.

### Failure Mode 3: Mixing Wails v2 and Wails v3 Alpha APIs
- **Symptom**: Hallucinating `application.New()` (Wails v3) alongside `wails.Run(&options.App{...})` (Wails v2), or inventing non-existent `@wailsio/runtime` imports.
- **Mandatory Countermeasure — Pin Exact Wails v2 Idioms**:
  - Go entrypoint MUST use `github.com/wailsapp/wails/v2` and `github.com/wailsapp/wails/v2/pkg/options`:
    ```go
    err := wails.Run(&options.App{
        Title:  "File Converter",
        Width:  960,
        Height: 680,
        AssetServer: &assetserver.Options{
            Assets: assets,
        },
        SingleInstanceLock: &options.SingleInstanceLock{
            UniqueId:               "FileConverterGo-AF9B72B5-F4E4-44B0-A3D9-B55B748EFE90",
            OnSecondInstanceLaunch: app.OnSecondInstanceLaunch,
        },
        OnStartup:  app.startup,
        OnShutdown: app.shutdown,
        Bind: []interface{}{
            app,
        },
    })
    ```
  - Go events MUST use `github.com/wailsapp/wails/v2/pkg/runtime` (`runtime.EventsEmit(ctx, "event:name", payload)`).
  - React frontend MUST import generated bindings from `../wailsjs/go/main/App` and events from `../wailsjs/runtime/runtime` (`EventsOn`, `EventsOff`, `WindowShow`, `Quit`).

### Failure Mode 4: CGO Build Fragility on Windows
- **Symptom**: Importing `gopkg.in/gographics/imagick.v3/imagick` (CGO C-bindings) which immediately fails `go build` on Windows without MSYS2/MinGW `MagickWand.h` pkg-config setup.
- **Mandatory Countermeasure**:
  - Keep `CGO_ENABLED=0` compatible (or pure Go + `golang.org/x/sys/windows` syscall DLL lazy-loading via `windows.NewLazySystemDLL`)!
  - Drive `ffmpeg.exe`, `magick.exe`, and `gswin64c.exe` as supervised child processes with `CREATE_NO_WINDOW`, streaming pipes, and Windows Job Objects, plus pure-Go image/ICO utilities (`image`, `golang.org/x/image`) where appropriate.

---

## 2. Windows PowerShell & UTF-8 Path Safety in Crush CLI

The parent workspace path on this machine may contain **non-ASCII / Thai Unicode characters** (e.g., `เดสก์ท็อป`) and spaces.

1. **Always Use Relative Paths in Shell & File Tools**:
   - GOOD: `../FileConverter/Application/FileConverter/ConversionJobs/ConversionJob.cs`
   - GOOD: `./docs/01_CONVERSION_ENGINE_SPEC.md`
   - BAD: Unquoted hardcoded `C:\Users\...\เดสก์ท็อป\...` passed to `cmd.exe` or legacy tools.
2. **Force UTF-8 Output Encoding in PowerShell Commands**:
   - Prefix shell commands that inspect text/logs with:
     ```powershell
     [Console]::OutputEncoding = [System.Text.Encoding]::UTF8;
     ```
3. **Never Block Interactive Prompts**:
   - Always pass non-interactive flags (`npm install --no-audit --no-fund`, `go test -count=1 ./...`, `cmd /c ...`). Never run watch-mode servers (`wails dev`, `npm run dev`) as blocking foreground commands unless explicitly testing with a bounded timeout.

---

## 3. Parallel Swarm File-Ownership Protocol (Crush Multi-Session)

When running multiple Crush CLI instances or subagents in parallel (Swarm Mode), **strictly respect file ownership boundaries** so agents never overwrite each other's work:

| Phase | Agent / Session Role | Allowed Write Scope | Read Scope |
| :--- | :--- | :--- | :--- |
| **Phase 1 (Reverse)** | `Agent-1-Engine` | `./docs/01_CONVERSION_ENGINE_SPEC.md` | `../FileConverter/**` |
| **Phase 1 (Reverse)** | `Agent-2-Shell-Config` | `./docs/02_SHELL_CLI_CONFIG_SPEC.md` | `../FileConverter/**` |
| **Phase 1 (Reverse)** | `Agent-3-UI-UX` | `./docs/03_UI_UX_STATE_SPEC.md` | `../FileConverter/**` |
| **Phase 1.5 (Audit)** | `Auditor-Reducer` | `documentation/specifications/00_MASTER_BLUEPRINT_GO_WAILS.md`, `documentation/reports/AUDIT_REPORT.md`, plus surgical fixes to `./docs/01..03_*.md` | `./docs/**`, `../FileConverter/**` |
| **Phase 2 (Build)** | `Worker-A-Config` | `./internal/config/**`, `./internal/pathutil/**`, `./internal/diagnostics/**` | `./docs/**`, `./internal/domain/**` |
| **Phase 2 (Build)** | `Worker-B-Engine` | `./internal/converter/**`, `./internal/engine/**`, `./internal/clipboard/**` | `./docs/**`, `./internal/domain/**` |
| **Phase 2 (Build)** | `Worker-C-Shell-IPC` | `./main.go`, `./app.go`, `./internal/ipc/**`, `./internal/shell/**`, `./cmd/**` | `./docs/**`, `./internal/**` |
| **Phase 2 (Build)** | `Worker-D-Frontend` | `./frontend/**` | `./docs/**`, `./app.go` |
| **Phase 3 (QA)** | `QA-Release-Engineer` | `./tests/**`, `./scripts/**`, `./build/**`, `documentation/reports/QA_RELEASE_REPORT.md` + bugfixes | Entire `./` workspace |

---

## 4. Recommended `.crushignore` / Context Hygiene

When exploring or indexing, ignore heavy binary/build directories so Qwen-3 Coder's context window stays 100% focused on source code and specifications:
- Ignore in `../FileConverter`: `Middleware/*.dll`, `Middleware/ffmpeg/ffmpeg.exe`, `Middleware/gs/*`, `Resources/Screenshots/*`, `Resources/Installer/*.pdn`, `**/bin/**`, `**/obj/**`.
- Ignore in `./`: `frontend/node_modules/**`, `frontend/dist/**`, `build/bin/**`, `tests/testdata/generated_500/**`.
