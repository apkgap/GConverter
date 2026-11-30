# 05 — Phase 2 Stage 0: foundation lock

- Agent name: `akiko-phase2-stage0-foundation` (write scope, 73 tool calls)
- Produced: `go.mod`, `wails.json`, `assets/`, `build/windows/`, `internal/domain/*`,
  frontend scaffold — all six gates green

```text
You are the Phase 2 **Stage 0 — Foundation Lock** coordinator for file-converter-go
(Go + Wails v2 + React port of legacy C# "File Converter" v2.2.0). Parallel workers will
later compile against ONLY what you create now, so exactness beats invention: the
blueprint contracts must be transcribed VERBATIM.

WORKSPACE: C:/Users/akega/OneDrive/เดสก์ท็อป/code/gap-img
- Project root (write here): file-converter-go/
- Legacy C# (STRICTLY READ-ONLY): FileConverter/
- MANDATORY READING before writing anything: file-converter-go/AGENTS.md, CRUSH.md,
  PROGRESS.md, and file-converter-go/docs/00_MASTER_BLUEPRINT_GO_WAILS.md IN FULL
  (2,254 lines — the locked contract; read in chunks).

TOOLING: Use Read/Write/Edit/Grep/Glob (Unicode-safe). Bash = mvdan/sh WITHOUT
grep/sed/head/wc; Node v24 + npm 11 + Go 1.27.4 installed; network works (wails v2.10.2
already in module cache). Always quote paths; relative paths after cd.

CREATE EXACTLY (nothing beyond this scope — no internal/config, internal/engine, app.go,
frontend app code; those are Workers A–D):
1. go.mod — module github.com/apkgap/file-converter-go, go 1.22, requiring
   github.com/wailsapp/wails/v2 v2.10.2 + golang.org/x/sys (final tidy), x/image.
2. wails.json — v2 schema: frontend build/dev commands (npm run build / npm run dev),
   info.productName "File Converter", productVersion, copyright.
3. assets/Settings.default.xml — byte-copy of
   ../FileConverter/Application/FileConverter/Settings.default.xml (76 presets,
   SerializationVersion 4) for //go:embed; assets/assets.go per blueprint.
4. build/windows/icon.ico (copy Resources/Icons/ApplicationIcon.ico) + info.json.
5. internal/domain/ — THE core deliverable: every code block from blueprint sections
   defining enums (OutputType, ConversionState, InputPostConversionAction,
   HardwareAccelMode, EncodingMode, VideoEncodingSpeed + 7th text-codec enum), the 17
   ConversionSettingKeys constants + 2 legacy aliases, 63-entry category map + 62-entry
   extension list, compat matrix, Preset/Settings structs with exact xml/json tags,
   per-type default seeding (Ico/Pdf empty, None error), DTOs (JobDTO, BatchProgressDTO,
   QueueSummaryDTO, CLIOptions), derived math (ETA, taskbar, auto-exit), the 9 interfaces
   (Converter, ServiceAPI, StoreAPI, TemplateAPI, Logger, ClipboardAPI, InstallerAPI,
   Forwarder, Clock), exit-code/error model — in logical files per blueprint names. Copy
   signatures/tags/constants EXACTLY; deviations = compile fixes only, list every one.
6. frontend/ scaffold only: package.json pinned per blueprint (React 18, Vite 5, TS strict
   true, Tailwind 3, zustand, @tanstack/react-virtual, lucide-react), tsconfig strict,
   vite.config, index.html, postcss/tailwind config, src/main.tsx + App.tsx placeholder
   importing ./types/domain (Workers D replaces), src/types/domain.ts mirror of
   internal/domain.
7. .gitignore (bin/, build/bin, frontend/node_modules, frontend/dist, *.exe).

HARD GATES (iterate until green): go build ./internal/domain/... exit 0; go vet same;
go mod tidy leaves domain green + go.sum present; cd frontend && npm install --no-audit
--no-fund succeeds && npx tsc --noEmit exit 0; git -C FileConverter status --short empty;
update file-converter-go/PROGRESS.md (Stage 0 DONE + gates + open issues + roster).

CONSTRAINTS: no worker-scope packages; do not modify docs/**; report every deviation +
anything under-specified for Workers A–D.
```
