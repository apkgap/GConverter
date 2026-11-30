# 06 — Phase 2 Worker A: config, pathutil, diagnostics

- Agent name: `freddy-workerA-config-pathutil` (write scope, 191 tool calls)
- Produced: `internal/config` (40 tests), `internal/pathutil` (16), `internal/diagnostics` (12)

```text
You are WORKER A of the Phase 2 build swarm for file-converter-go (Go + Wails v2 port of
legacy C# "File Converter" v2.2.0). Parallel workers B (converter/engine/clipboard), C
(app/ipc/shell/cmd), D (frontend) are running at the same time — stay strictly inside
your write scope and NEVER touch shared files (merge conflicts with them are fatal).

WORKSPACE: C:/Users/akega/OneDrive/เดสก์ท็อป/code/gap-img (Thai Unicode in path — after
cd, use relative paths; the file tools handle absolute Unicode paths fine).

WRITE SCOPE (the only places you may create/edit):
- file-converter-go/internal/config/**
- file-converter-go/internal/pathutil/**
- file-converter-go/internal/diagnostics/**
- file-converter-go/BUILDLOG_A.md (your crash-resume checkpoint — write it incrementally)
Do NOT modify: docs/**, internal/domain/** (frozen contract), go.mod/go.sum, main.go,
app.go, other internal/* dirs, frontend/**, FileConverter/** (legacy read-only).

MANDATORY READING before code (in order): file-converter-go/AGENTS.md + CRUSH.md,
PROGRESS.md (esp. "Open issues (Stage 0)" items 3 and 6), docs/00_MASTER_BLUEPRINT_GO_WAILS
.md IN FULL (the locked contract: interfaces StoreAPI/TemplateAPI/Logger, event names,
type names you must implement EXACTLY), docs/02_PRESETS_AND_FILES.md (your primary spec),
docs/01 §2 for settings-key semantics. Legacy C# files you will cross-check read-only:
FileConverter/Application/FileConverter/{Settings.cs, PathHelpers.cs, XmlHelpers.cs,
Registry.cs, Services/SettingsService*.cs, ConversionPreset/*.cs} and FileConverter/
Application/FileConverterExtension/PathHelpers.cs + XmlHelpers.cs, file-converter-go/
assets/Settings.default.xml + ../FileConverter/PresetSamples/*.xml.

TOOLING/ENV: bash is mvdan/sh WITHOUT grep/sed/head/wc — use Read/Write/Edit/Grep/Glob;
python available; Node/go on PATH. Go deps PRE-CACHED & PINNED (wails v2.10.2, x/sys
v0.30.0, x/image v0.24.0): do NOT run go get <pkg>@latest; prefer stdlib; if a new dep is
truly needed add with an exact cached version and note it.

DELIVERABLES (zero stubs, zero TODO, zero example-only coverage):
1. internal/config — full XML v4 engine implementing domain.StoreAPI: custom Marshal/
   Unmarshal for legacy-compatible XML (root <Settings SerializationVersion="4">,
   <ConversionPreset Name OutputType IsDefaultSettings>, FLAT repeated <InputTypes>,
   <Settings Key="..." Value="..."/> children — open issue #3: encoding/xml cannot map
   attributes into map[string]string, solve with a wire-type wrapper IN internal/config,
   never edit domain), <OutputFileNameTemplate>, <InputPostConversionAction> exact enum
   text. Loader with legacy merge semantics (default next to exe + //go:embed fallback,
   %LOCALAPPDATA%\FileConverter\Settings.user.xml, corrupt file auto-delete+rebuild),
   v1→v4 migration implementing ALL rules from docs/02 §4 (VideoEncodingSpeed spaced→
   PascalCase ≤v2, comma→dot scales ≤v3, Bitrate→AudioBitrate, Encoding→AudioEncodingMode,
   relevance pruning, InputTypes lowercase/coercion, duration clamp, post-install refresh
   + version stamp). Preset CRUD + '/'-folder hierarchy + GetPresetFromName exact legacy
   semantics + duplicate behavior + Clean()/Merge() + single-preset XML import/export
   compatible with ../FileConverter/PresetSamples/*.xml. Registry.xml load/save +
   HKCU\Software\FileConverter (Path, DisplayPresetIcons) via x/sys/windows. Save via
   temp-file + atomic replace.
   Tests: parse the REAL embedded assets XML (76 presets golden table — generate a compact
   golden JSON with python, embed in testdata; assert counts, folder groups, spot rows with
   verbatim values incl. &quot; custom commands); round-trip byte-stable; each migration
   rule with synthetic v1/v2/v3 docs; PresetSamples import all 3.
2. internal/pathutil — domain.TemplateAPI implementing docs/02 §5 order-of-operations
   EXACTLY: all 24 token forms (21 literals + (dN)/(DN) ancestor math
   len(dirs)-1-index incl. drive-token-at-max-N + UNC empty segments, (d:fmt) C#→Go date
   format table + '/'→'-' ':'→"'" sanitize), case-sensitivity + unknown-token behavior;
   mutex-reservation GenerateUniquePath (both overloads, " (2)" start, thread-safe across
   500 concurrent jobs); IsPathValid verbatim regex semantics (document: no reserved-name
   check); CreateFolders, IsOnCDDrive (GetDriveType), helpers; Thai/CJK/emoji/UNC fixtures.
3. internal/diagnostics — thread-safe logger implementing domain.Logger: ring buffer
   (documented size), FirstErrorCode (first error wins), legacy-format append to
   %LOCALAPPDATA%\FileConverter\Diagnostics.log (header, CRLF, thread tabs), injectable
   sink for Wails events (no wails import), Tabs() export shape per blueprint.

GATES (verbatim outputs into BUILDLOG_A.md): go build ./internal/... ; go vet the three
packages; go test -count=1 the three packages (record -race block verbatim if the sandbox
blocks it and compensate with -count=5 repeats of concurrency tests); anti-slop self-scan
0 hits; git -C FileConverter status --short empty.

REPORT: file tree, gate outputs, test counts, every deviation/interpretation, and the
constructor/API sheet Worker C will wire against.
```
