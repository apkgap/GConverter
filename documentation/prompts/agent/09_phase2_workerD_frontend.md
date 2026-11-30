# 09 — Phase 2 Worker D: React frontend

- Agent name: `luka-workerD-frontend` (write scope, 138 tool calls)
- Produced: full `frontend/src` (29 files) + hand-frozen wailsjs shims + i18n generator

```text
You are WORKER D of the Phase 2 build swarm for file-converter-go (Go + Wails v2.10.2 port
of legacy C# "File Converter" v2.2.0, WPF→React). Parallel workers A (config/pathutil/
diagnostics), B (converter/engine/clipboard), C (app/ipc/shell/cmd/i18n) run at the same
time — your write scope is ONLY the frontend; NEVER touch shared files.

WORKSPACE: C:/Users/akega/OneDrive/เดสก์ท็อป/code/gap-img (Thai Unicode in path — after
cd, relative paths; file tools handle absolute Unicode).

WRITE SCOPE: file-converter-go/frontend/** ONLY (replace Stage 0 placeholder src/main.tsx,
src/App.tsx; keep package.json/tsconfig/vite/tailwind config unless a build fix is
required — note any such change in your log). Plus file-converter-go/BUILDLOG_D.md.
Do NOT modify: docs/**, internal/**, go.mod/go.sum, main.go/app.go, assets/**,
FileConverter/** (legacy read-only).

MANDATORY READING before code:
1. file-converter-go/AGENTS.md + CRUSH.md (React 18 + STRICT TS (zero any), Tailwind,
   Zustand, @tanstack/react-virtual, NO Wails v3 runtime imports)
2. file-converter-go/PROGRESS.md — "Open issues (Stage 0)" items 1, 4, 5: JobDTO wire
   field is inputCategory (Go tag wins over §5.1 TS category — read the inputCategory
   field in your TS interface); frozen wailsjs shims; frontend/dist is your output
   artifact.
3. file-converter-go/docs/00_MASTER_BLUEPRINT_GO_WAILS.md IN FULL (chunked) — the locked
   UI contract: 27 bound method names + signatures, 7 events (jobs:batch-updated @80ms
   with forced terminal flush, queue:summary, jobs:completed {allSucceed},
   app:auto-exit-countdown, app:navigate, diagnostics:entry, settings:changed), the frozen
   ../wailsjs/go/main/App + ../wailsjs/runtime/runtime shim convention behind a
   src/lib/wails.ts gateway.
4. file-converter-go/docs/03_QUEUE_AND_SYSTEM_CONTRACT.md — YOUR primary spec: window/page
   matrix + app:navigate targets, job row anatomy, exact state color hex table, ETA formula
   parity (implement in TS mirroring docs/03), taskbar/overall progress aggregation,
   auto-exit countdown UX + which events call CancelAutoExit (window-open cancels only per
   corrected spec — mouse-click-stays-open was a false brief assumption), settings tree
   CRUD/drag-drop rules, per-OutputType settings matrix + slider tick lists, global
   settings section (language, max simultaneous, hardware accel Off/CUDA/AMF incl. the
   Avif ComboBox BUG FIX locked in docs/00 — Avif must be selectable), diagnostics view
   (NOTE: legacy had no copy/export buttons — blueprint adds them; that's allowed), help
   onboarding, 154-key i18n catalog + 28 locales (C generates assets/i18n; UI language
   switch via the blueprint's i18n path + localStorage + EN fallback + TH).
Also read file-converter-go/frontend/src/types/domain.ts (Stage 0 mirror — extend, don't
break, existing exports).

TOOLING: mvdan/sh WITHOUT grep/sed/head/wc/pwsh; Node v24 + npm 11, node_modules ALREADY
installed by Stage 0 (react 18.3.1, zustand 5.1.0, @tanstack/react-virtual 3.14.28,
lucide-react 0.469.0, vite 5.4.21, typescript 5.6.3, tailwind 3.4.19). If you need a new
npm package, avoid unless truly required; npm install --no-audit --no-fund --loglevel=
error <pkg> allowed (network OK). npx tsc --noEmit, npm run build allowed.

CRITICAL WIRING REALITY: Worker C's Go app may not compile yet, so hand-write the
wailsjs-style shims exactly per docs/00: frontend/wailsjs/go/main/App.d.ts + .js (each
method → window.go.main.App.<Method>(args) returning Promise), frontend/wailsjs/runtime/
runtime.d.ts + .js (EventsOn/EventsOff/WindowShow/Quit/BrowserOpenURL wrappers over
window.runtime), ALL routed through src/lib/wails.ts (single gateway module: typed API
object + typed event subscription helpers + a mockMode toggle for standalone dev —
mockMode must be opt-in via query param/env ONLY and never the default in production
build, and mock data must be clearly test-only fixtures, not faking conversions in the
shipped path). Every one of the 27 bound methods gets an exact TS signature matching
docs/00.

DELIVERABLES (strict TS, zero any/TODO/stub/example-slices):
1. QueueView (virtualized): @tanstack/react-virtual row list rendering 500–5,000 jobs
   @60fps (fixed-height rows + overscan), per-job: state badge with EXACT hex from docs/03
   color table, preset name, path with middle-ellipsis CSS, animated progress bar
   (throttled batch updates only — subscribe via jobs:batch-updated, never per-job event),
   speed/ETA (TS port of ETA formula: progress==0 guard, elapsed math, "Prepare conversion"
   wording per corrected spec), expandable failure detail, per-job Cancel button (disabled
   by state rules from docs/03), header with Done/Total/failed counts + throughput +
   overall progress bar (taskbar aggregation formula), Cancel All + Open Diagnostics +
   Open Settings buttons, drop-zone (drag files onto window → enqueue), empty-state help
   onboarding when launched with no args.
2. AutoExitBanner: countdown bar from app:auto-exit-countdown events ("Exiting in Ns..."
   verbatim string keys from i18n catalog), click/keypress/scroll → CancelAutoExit() (wire
   per CORRECTED trigger matrix), visible only during countdown state.
3. SettingsView: left preset tree (folders/presets from hierarchical FullName, drag-drop
   reorder + reparent with the corrected CRUD rules incl. default-preset handling per
   docs/03 corrections), toolbar Add Preset/Add Folder/Duplicate/Delete/Import XML/Export
   XML (bound methods), right inspector: input-extension matrix grouped by 6 categories
   with tri-state checkboxes + individual pills (62-extension list), OutputType selector
   WITH Avif present (legacy bug fix), dynamic per-OutputType control matrix from docs/03's
   exact relevance/tick lists: audio EncodingMode + bitrate/quality sliders, channels,
   video quality, speed dropdown (9), scale %, rotation 0/90/180/270, fps, enable
   audio/video toggles, custom FFmpeg toggle+textarea, image quality, clamp-PO2, max-size,
   post-conversion action, filename template input + token chips + live preview via
   PreviewOutputPath; global settings tab: language select (27+), max simultaneous
   (0=auto..32), hardware accel Off/CUDA/AMF, auto-exit toggle + 0–10s slider, clipboard
   toggle, DisplayPresetIcons toggle, Register/Refresh + Unregister context-menu buttons
   with status line, CheckUpgrade toggle; state via Zustand stores mirroring domain; save
   via SaveSettings + settings:changed re-sync.
4. DiagnosticsView: live log from diagnostics:entry (level color, timestamp, message,
   error code badge), filter, auto-scroll pause, Copy All + Export Log (blueprint-added),
   virtualized.
5. HelpView + UpgradeView: onboarding, upgrade card via bound methods reflecting the FIXED
   chain not the legacy dead code.
6. App shell: header/nav reacting to app:navigate, window controls minimal, dark/light
   palette from docs/03 Colors.xaml hexes as Tailwind theme, i18n provider (EN static
   fallback generated 154-key catalog + runtime fetch of /locales/<code>.json served from
   C's assets — add a small vite plugin copying assets/i18n into dist/locales), typed
   catalog (frontend/scripts/gen-i18n-keys.mjs generator run once, output committed).
7. Keep npm run build = tsc --noEmit && vite build green; dist output consumed by Worker
   C's go:embed — ensure vite config base:'./'.

GATES (verbatim into BUILDLOG_D.md): cd file-converter-go/frontend && npx tsc --noEmit
exit 0 AND npm run build exit 0 producing frontend/dist/index.html; strict-mode audit over
src for ": any", "as any", "@ts-ignore", TODO, FIXME, mock data outside mock fixtures →
zero; 17 OutputTypes all present in selector + matrix render; 27 bound methods all with
TS signatures + call sites or documented-as-unused; git -C FileConverter status --short
empty.

REPORT: file tree, gate outputs, dist size, bound-method coverage table 27/27, event
coverage 7/7, locale handling summary, strict-TS audit result, deviations/assumptions for
QA (esp. wailsjs shim shapes you froze and anything Worker C must name-match).
```
