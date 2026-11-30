# BUILDLOG_D — Worker D (frontend) crash-resume checkpoint

> Scope: `frontend/**` only (+ this file). Phase 2 Stage 1. Specs: docs/00 § 5/§ 9/§ 12-16,
> docs/03 § 4/§ 5/§ 6. Last updated: 2026-11-28 — **Stage 1 frontend build DELIVERED, gates green.**

## Status

DONE — all deliverables implemented and compiling. No known open work inside Worker D scope.

## Gate results (verbatim runs, from `file-converter-go/frontend/`)

| Gate | Command | Result |
|---|---|---|
| Strict TS | `npx tsc --noEmit` | **exit 0**, zero diagnostics (2nd run after fixes; `noUnusedLocals`/`noUnusedParameters`/`strict` on) |
| Build | `npm run build` (= `tsc --noEmit && vite build`) | **exit 0** — vite 5.4.21, 1617 modules, built in ~1.6 s |
| Artifact | `frontend/dist/index.html` | exists (400 B), references `./assets/…` (relative base — wails asset-server / go:embed compatible) |
| dist size | whole `dist/` | **31 files, 628,972 B** (JS 296.47 kB / gzip 88.70 kB, CSS 18.35 kB / gzip 4.47 kB, + 28 locale JSONs copied to `dist/locales/`) |
| Strict-mode audit | grep `: any`, `as any`, `@ts-ignore`, `@ts-expect-error`, `TODO`, `FIXME`, `mock(`, placeholder-stubs over `src/**` | **0 hits** for the forbidden patterns. 4 benign matches of the word "placeholder" only: `{0}/{1}` resx-placeholder comments + HTML `placeholder=` attributes on the import/export path fields — no stub/fake data |
| OutputType coverage | selector + matrix render path | **17/17** (`Ogg Mp3 Aac Flac Wav Mkv Mp4 Ogv Webm Avi Png Jpg Webp Avif Ico Gif Pdf`; Avif present = legacy ComboBox bug fixed; Ico/Pdf render the legacy EmptyDataTemplate as an explicit empty form) |
| Bound methods | call-site scan outside gateway/mocks | **27/27 used** (table below) |
| Events | subscription scan in `App.tsx` | **7/7** subscribed once at shell mount with unsubscribe cleanup |
| Legacy repo | `git -C FileConverter status --short` | **empty**, exit 0 |
| Catalog | `node scripts/gen-i18n-keys.mjs` | parsed **161** docs/03 § 5.2 keys → pruned 7 dead → **154 shipped** (matches § 5.2 audit exactly) |

## Files created / replaced (frontend/)

```text
frontend/
├── wailsjs/                            # HAND-WRITTEN shims (docs/00 § 5.4)
│   ├── go/main/App.d.ts                # 27 method signatures, args = Go param names
│   ├── go/main/App.js                  # window.go.main.App.<Method> convention
│   ├── runtime/runtime.d.ts            # VERBATIM copy of wails v2.10.2 generated wrapper
│   └── runtime/runtime.js              # (internal/frontend/runtime/wrapper/*) — regeneration-identical
├── scripts/gen-i18n-keys.mjs           # docs/03 § 5.2 → catalog generator (one-run, committed output)
├── src/
│   ├── main.tsx                        # (unchanged from Stage 0)
│   ├── App.tsx                         # REPLACED: shell, nav, boot, 7-event wiring, drop, auto-exit
│   ├── index.css                       # REPLACED: tailwind + CSS-var palette + middle-ellipsis + slider chrome
│   ├── vite-env.d.ts                   # vite/client types + VITE_FC_MOCK
│   ├── types/domain.ts                 # EXTENDED: JobDTO.inputCategory (required) + optional `category`
│   │                                   #   alias + LOCALES (28-code list verbatim § 14) + OUTPUT_TYPES
│   ├── lib/wails.ts                    # THE gateway: api(27) + events(7) + runtimeSurface + mockMode
│   ├── lib/api.ts                      # ApiSurface/EventSurface/RuntimeSurface types
│   ├── lib/domainMath.ts               # § 2.4-§ 2.10 TS ports (compat, seeding, ETA, aggregates…)
│   ├── lib/validation.ts               # PresetNode.cs verbatim validation strings + uniquifier
│   ├── lib/theme.ts                    # § 4.2 exact state-color hex table + palette anchors
│   ├── lib/mock/fixtures.ts            # TEST-ONLY seed data (5 states ×1 job, settings, appinfo)
│   ├── lib/mock/bridge.ts              # TEST-ONLY ApiSurface/EventSurface emulator + progress sim
│   ├── i18n/catalog.ts                 # GENERATED: 154-key typed union + EN dictionary
│   ├── i18n/translate.ts               # t()/enumDisplayName/ObjectToLocalizedString convention
│   ├── stores/queueStore.ts            # Map-merge batch deltas (ids + byId), summary, ETA clock
│   ├── stores/settingsStore.ts         # draft/baseline + CRUD via bound methods
│   ├── stores/diagnosticsStore.ts      # live rows (cap 10k), filters, auto-scroll flag
│   ├── stores/uiStore.ts               # page, theme, countdown, drop state, boot error
│   ├── components/JobRow.tsx           # memoized virtualized row (state colors, ETA, cancel rules)
│   ├── components/AutoExitBanner.tsx   # countdown bar + corrected cancel wiring
│   ├── components/PresetTree.tsx       # drop-zone math (halves/thirds), CheckDropTarget, move rules
│   ├── components/ExtensionMatrix.tsx  # 6 categories tri-state + 62-extension pills + Office errors
│   ├── components/OutputTypeMatrix.tsx # § 4.4 control matrix (ticks/bands/defaults verbatim)
│   ├── components/TickSlider.tsx       # snap-to-tick slider, blue recommended band, kbit/s & P0/P1
│   ├── components/PathMiddle.tsx       # middle-ellipsis path rendering
│   └── views/QueueView|SettingsView|DiagnosticsView|HelpView|UpgradeView.tsx
```

Config deltas (allowed "if a build fix is required" — each justified):
- **vite.config.ts**: `base:'./'` (wails asset server, REQUIRED by brief), `@` path alias
  (`tsconfig paths` + vite `resolve.alias`), plus the `fc-locales-from-assets` plugin (dev middleware +
  `closeBundle` copy of `../assets/i18n/*.json` → `dist/locales/`), implementing docs/00 § 1
  "src/i18n … imported from assets/i18n via Vite" without failing the build when the folder is absent.
- **tsconfig.json**: `include: ["src","wailsjs"]` so the hand-written shim d.ts files are covered,
  and `paths: { "@/*": ["./src/*"] }`.
- **tailwind.config.js**: `fc.*` color tokens (docs/03 § 4.2 hexes) + `darkMode:'class'`; semantic
  tokens are CSS-var-backed so the dark palette (port addition) can remap them.
- **package.json / postcss / index.html**: untouched.

## Bound-method coverage (27/27)

| # | Method | Call site(s) |
|---|---|---|
| 1 | GetAppInfo | AboutTab (SettingsView) |
| 2 | GetSettings | App boot, settingsStore.load |
| 3 | SaveSettings | settingsStore.commitSave |
| 4 | RevertSettings | settingsStore.revert (Ok/Close = legacy "close without save") |
| 5 | GetPresets | settingsStore.refreshPresets (after CRUD/import) |
| 6 | SavePreset | addPreset, duplicatePreset |
| 7 | DeletePreset | deletePreset (no default protection — § 4.3 parity) |
| 8 | RenamePreset | PresetInspector.commitRename |
| 9 | CreatePresetFolder | addFolder (unique-name return drives selection) |
| 10 | ImportPresets | toolbar Import (path field) |
| 11 | ExportPresets | toolbar Export (path field; folder expands recursively) |
| 12 | PreviewOutputPath | template live sample (debounced, sample input per docs/02 § 5.6) |
| 13 | ValidateTemplate | template error line (debounced) |
| 14 | GetJobs | App boot snapshot |
| 15 | EnqueueFiles | drop handler (runtime OnFileDrop + DOM fallback) |
| 16 | CancelJob | JobRow cancel button |
| 17 | CancelAllJobs | header Cancel-All |
| 18 | CancelAutoExit | AutoExitBanner + § 6.5 user-activity listeners |
| 19 | ShowWindow | nav tiles (Settings/Diag/Help/Upgrade) |
| 20 | CloseWindow | nav-to-queue cascade, Help Ok, Settings Ok, Upgrade Ok |
| 21 | GetDiagnosticsLogs | DiagnosticsView mount (tab chips + file paths) |
| 22 | RegisterContextMenu | Application tab Register/Refresh + status line |
| 23 | UnregisterContextMenu | Application tab Unregister + status line |
| 24 | CheckForUpgrade | App boot (auto-open Upgrade when available), UpgradeView refresh, About |
| 25 | GetLocales | App boot (catalog prefetch set) |
| 26 | SetLocale | Application tab language select |
| 27 | GetExtensionMatrix | ExtensionMatrix (server matrix; local § 2.4 fallback on failure) |

## Event coverage (7/7 — all subscribed once in App.tsx)

| Event | Handler |
|---|---|
| jobs:batch-updated | queueStore.applyBatch (Map-merge, never array-replace; `generatedAt` = ETA clock) |
| queue:summary | queueStore.applySummary (header + taskbar aggregation fields) |
| jobs:completed | summary.allSucceed merge (payload normalized: `allSucceed` OR `AllConversionsSucceed`) |
| app:auto-exit-countdown | uiStore.applyCountdown (NaN/cancelled hides banner) |
| app:navigate | uiStore.setPage |
| diagnostics:entry | diagnosticsStore.addEntry |
| settings:changed | settingsStore.applyExternal + language re-sync |

## Locale handling summary

- EN: static 154-key catalog in `src/i18n/catalog.ts` (generated from docs/03 § 5.2 — normative
  table, verbatim values incl. the multi-line `OutputFilePathTemplateHelp` and backslash sample path).
  Resolves with zero network/Go dependency (fallback for every failure mode).
- Other 26-27 catalogs: fetched at runtime from `/locales/<code>.json` — the Vite plugin copies
  Worker C's `assets/i18n/*.json` into `dist/locales/` at build and serves them in dev
  (docs/00 § 1 "imported from assets/i18n via Vite"; no bound catalog-content method exists in § 5.2,
  so this is the only contract-compliant channel). Missing file → silent EN fallback (one fetch
  attempt per code per session).
- Switch path: Settings select → optimistic `setLanguage` + `SetLocale` bound call + `settings:changed`
  re-seed; localStorage mirror `fc.language` for the boot moment before GetSettings resolves.
- `enumDisplayName(typeName, value)` is the single implementation of the
  `{TypeName}{Value-without-spaces}Name` convention (docs/03 § 6.7 mandate) with the legacy
  "missing resource renders the key" behavior.
- Note: docs/00 § 9 prose says "27 dictionaries" but its own `Locales()` literal (§ 14) lists **28**
  codes; domain.ts mirrors the literal verbatim and assets/i18n ships 28 JSONs — consistent.
- No RTL mirroring (docs/03 § 5.4 parity); `dir="ltr"` forced on shell + `<html>`.

## mockMode isolation

- Opt-in ONLY: `?fcmock=1` query param or `VITE_FC_MOCK=1` build env. Default (and the production
  `npm run build` output) has mockMode false; with no Wails bridge the gateway rejects every call
  with `NO_BRIDGE_MESSAGE` and shows an operator banner — never fake data.
- Fixtures/simulator live exclusively in `src/lib/mock/{fixtures,bridge}.ts`, header-banner labels the
  harness, and the progress simulator only mutates fixture job objects. `resetMockState()` is called
  from the gateway only when mockMode.

## Deviations & assumptions for QA / Worker C integration

1. **Frozen shim shapes** (name-match requirements for Worker C's bound App):
   - `App.js` calls `window.go.main.App.<GoMethodName>` with the § 5.2 TS names above — Go method
     names identical to the table (already the frozen contract).
   - `runtime.{d.ts,js}` are byte-copies of the wails v2.10.2 generated wrapper (`EventsOn`,
     `EventsOff`, `OnFileDrop`, `OnFileDropOff`, `CanResolveFilePaths`, `BrowserOpenURL`,
     `WindowShow`, `Quit`, …) → Phase-3 `wails build` regeneration is a no-op diff.
2. **Wire normalizations in the gateway** (PROGRESS open issues 1-2): JobDTO `inputCategory` is the
   read field (alias `category` tolerated); `jobs:completed` accepts `{allSucceed}` and
   `{AllConversionsSucceed}`. Worker C may align either way.
3. **Import/Export XML paths**: Wails v2.10.2 runtime has NO file dialogs (verified against the
   module-cache wrapper). Settings toolbar uses path text fields instead of legacy
   OpenFileDialog/SaveFileDialog. If Worker C wants real dialogs, bind a picker method — frontend
   call sites are one-liners in `settingsStore.importPresets/exportPresets`.
4. **Drop-zone paths**: primary channel is `runtime.OnFileDrop` (absolute paths); DOM DataTransfer
   fallback uses `File.path` when the host exposes it, otherwise an honest status line (Explorer
   context menu remains the primary enqueue UX per docs/00 § 6).
5. **Header stats bar** (Done/Total/failed/throughput/overall bar) and **Diagnostics Copy-All/Export**
   are blueprint-added (legacy § 3.4/§ 4.5 had none) — allowed by the brief.
6. **Auto-exit triggers**: implemented per the CORRECTED matrix — legacy cancel sites are Go-side
   (opening Settings/Diagnostics/Upgrade via ShowWindow); the frontend additionally wires pointer-down/
   wheel/keydown + banner click → `CancelAutoExit` as the docs/03 § 6.5 port addition (never relied
   on as legacy behavior).
7. **Max-simultaneous**: rendered as 0..32 with 0 = auto (brief) — legacy slider was 1..16
   (docs/03 § 4.3 Tab-2); recorded deviation, math note shown inline.
8. **ImageMaximumSize + DisplayPresetIcons**: rendered in the inspector/global tab per the brief but
   labeled with raw names (no frozen-catalog strings exist for them); DisplayPresetIcons persists to
   localStorage only — legacy registry value has no bound setter (§ 5.2). QA: if C adds
   `SetRegistryValue`-style binding, swap the persistence line.
9. **Per-OutputType Avif controls**: legacy shipped no data template; the matrix renders the seeded
   image control set (quality 50 / scale / rotation / clamp / max-size) — the locked bug fix.
10. **Tree CRUD vs Save**: add/dup/delete/folder/import/export run through bound methods immediately
    (per brief); drag-drop reorder/rename are draft-only until Save (legacy "nothing applies until
    Save" § 4.3). Both paths converge on SaveSettings which Go-side runs Clean().
11. **GetExtensionMatrix checked-state semantics**: signature carries no preset context, so the
    frontend overlays `preset.inputTypes` locally for the check marks and uses the response for
    category filtering + Office availability errors. Worker C: return unchecked entries; ordering
    by § 2.4 category order preferred (frontend falls back to local tables on error).

## Crash-resume notes

- If this session died: gates above are reproducible with
  `cd file-converter-go/frontend && npx tsc --noEmit && npm run build`.
- Regenerate the catalog only after docs/03 changes: `node scripts/gen-i18n-keys.mjs`
  (it hard-fails unless 161→154 counts hold).
- An earlier path-encoding accident created stray `OneDrive/…` sibling dirs; two files were rescued
  into the real tree and the strays removed (deleted `…เดسก์ท็อป` + `…U+C2A4` variants only).
  `FileConverter/` git status verified clean afterwards.
