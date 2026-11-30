# UPDATE_FLOW — GConverter self-update contract (feed, assets, swap, failure modes)

> Owner: self-update session (post-perf workstream), branch `dev`.
> Complements docs/00 § 5 (frozen 27 bound methods / 8 events) — everything here is ADDITIVE and
> registered in the contract ledger below. The legacy install-on-exit chain of docs/03 § 7
> A1–A3 is NOT reproduced in any form; this document defines the replacement.

## 1. Feed contract (OUR repository)

- Endpoint: `https://api.github.com/repos/apkgap/GConverter/releases/latest`
  (constant `updater.DefaultFeedURL`). The old Tichau/FileConverter `version.xml` feed is gone —
  it advertised the abandoned upstream, which is why the legacy page could never find OUR builds.
- Request rules: HTTPS mandatory (scheme-checked on every redirect hop), hosts pinned to
  `api.github.com`, `github.com`, `codeload.github.com`, `objects.githubusercontent.com`,
  `release-assets.githubusercontent.com`, full TLS verification (TLS ≥1.2, no skip-verify),
  `User-Agent: GConverter-updater`, `Accept: application/vnd.github+json`, whole-probe budget 5 s
  (manifest + checksums.txt share one context deadline).
- Parsing: `tag_name` must be a version (`v2.2.2`, `2.2.2`, or two-segment `v2.2` → patch 0; a
  leading `v` is stripped). Comparison uses the frozen `versionNewer` semantics
  (Major→Minor→Patch, legacy `Version.cs:75-90`) against the embedded app version
  (`internal/ipc.VersionMajor/Minor/Patch`, currently 2.2.0).
- Failure states are never dialogs and never silent lies:
  | Outcome | App behaviour |
  |---|---|
  | HTTP 404 (no release published yet) | `CheckForUpgrade` → nil; status `noRelease: true`, `checkError: "no GitHub release has been published yet"`; Upgrade page shows the honest "nothing published yet" notice |
  | Offline / DNS / TLS / timeout / 5xx | status `checkError` with the cause; last known finding kept; the daily Registry gate is NOT stamped (a failed check retries on the next click) |
  | Malformed JSON / unusable tag / no usable zip | same cannot-check channel, classified `malformed` in the log line |
- The legacy one-day `LastUpdateCheckDate` gate (docs/03 § 4.6) is KEPT verbatim, including the
  FILETIME text format the ORIGINAL File Converter needs to read the shared Registry.xml without
  a modal (C-1 defect, docs/PERF_AB_REPORT.md) and the tolerant reader for old bad values.

## 2. Release asset naming convention (for every future tag)

A release of version `X.Y.Z` must publish:

1. **`GConverter-X.Y.Z-win64.zip`** — the payload. The parser prefers the exact three-segment
   name; it also accepts the display form for zero patches (`GConverter-X.Y-win64.zip`, the
   2.2/2.2.1 historical artifacts) and falls back to a single `GConverter-*-win64.zip` asset when
   the tag naming drifts (several different archives → the release is rejected as ambiguous).
2. **`checksums.txt`** (strongly recommended) — one sha256 per line, coreutils text or binary
   mode (`<64-hex>  GConverter-X.Y.Z-win64.zip` or `<64-hex> *name`), CRLF/blank lines tolerated.
   Its entry for the archive wins over GitHub's own asset `digest` field; with neither, the
   archive is staged UNVERIFIED (logged) and the UI must show the size + the unverified warning
   before the user confirms the download.

ZIP layout: one common root folder (`GConverter-X.Y.Z-win64/…`) containing the portable folder —
`gconverter.exe`, `gconverter-launcher.exe`, `ffmpeg.exe` + license texts, README/LICENSE. The
updater strips exactly one shared root component and copies the rest, preserving subfolders. A
flat zip is kept flat. Every payload file must be a relative path — absolute paths, drive letters
and `..` segments reject the WHOLE archive (nothing is applied, the zip is deleted).

## 3. Staging + write targets

- Staging folder: `%LOCALAPPDATA%\GConverter\update\`
  (`<staging>\GConverter-X.Y.Z-win64.zip`, `<staging>\unpacked\X.Y.Z\…`, `<staging>\backup\`,
  `<staging>\pending-swap.json`). Download cap 300 MB (Content-Length AND stream-side),
  per-file unpack cap 300 MB, total unpack cap 600 MB.
- The ONLY write targets are the staging folder and the application folder (the directory of the
  running exe). Settings (`%LOCALAPPDATA%\FileConverter\*.xml`), diagnostics, input lists and
  every user file outside the app folder are never touched; a `Settings.user.xml` sitting in the
  app folder survives a swap untouched unless the release archive itself carries that name.
- No elevation, ever. The HKCU context-menu registration (`HKCU\Software\Classes\shell\GConverter`,
  `HKCU\Software\GConverter\Path`) keeps working across updates because the swap writes the new
  binaries back to the SAME paths — the registry values are path references, not hashes.

## 4. Bound surface (all additive — contract ledger)

New bound methods on `App` (Wails: `window.go.main.App.*`; implementations in `app_upgrade.go`):

| Method (Go) | TS name | Signature | Semantics |
|---|---|---|---|
| `DownloadUpdate(confirm bool) error` | `DownloadUpdate` | `(confirm: boolean): Promise<void>` | async start of download→verify→unpack→stage; `confirm=false` rejects with `update download requires explicit user confirmation` (same gate style as `InstallMiddleware`). Progress/terminal states arrive on `update:progress`. |
| `GetUpdateStatus() updater.Status` | `GetUpdateStatus` | `(): Promise<UpdaterStatus>` | state machine snapshot (below). |
| `ApplyUpdate() error` | `ApplyUpdate` | `(): Promise<void>` | performs the swap NOW (§ 5); refuses while non-terminal conversion jobs exist; on a locked exe DEFERS to next startup; success relaunches and exits the process with code 0. |
| `CancelUpdate() bool` | `CancelUpdate` | `(): Promise<boolean>` | aborts an in-flight download, deletes partials; false = nothing running. |
| `CleanupAfterUpdate() int` | `CleanupAfterUpdate` | `(): Promise<number>` | sweeps `<exe>.old-<ts>` remnants + stale staging; also called automatically from `startup()` (`upgradeMaintenance`, app.go — additive line). |

New event (9th): **`update:progress`** — payload is ONE `updater.Status` JSON object:

```ts
interface UpdaterStatus {
  state: 'idle' | 'downloading' | 'verifying' | 'staged' | 'swapping' | 'error';
  percent?: number;          // nil omitted; download owns 0–90, verify 92, unpack 98, staged 100
  bytesDone: number;
  bytesTotal: number;        // 0 = no Content-Length (indeterminate bar)
  stagedPath?: string;       // verified archive in the staging folder
  newVersion?: string;       // pending release version (display form, e.g. "2.2.2")
  assetName?: string;
  assetSize?: number;        // from the release manifest — shown BEFORE confirming a download
  hasChecksum: boolean;
  checksumSource?: string;   // "checksums.txt" | "asset digest" | "" (unverified)
  deferred?: boolean;        // swap deferred to next startup (locked exe)
  checkError?: string;       // last feed check note ("cannot check" state)
  noRelease?: boolean;       // the 404 case: nothing published yet
  lastCheck?: string;        // RFC3339 UTC
  error?: string;            // terminal failure of the last operation
}
```

Emission rule: ALWAYS on a state transition; byte-progress ticks are throttled to ≤ 10 Hz
(100 ms floor, internal/updater `publish`). The frontend (`src/lib/updater.ts` → `UpgradeView`)
never rate-limits again (docs/00 § 5.3 rule).

Frozen things untouched: the 27 § 5.2 methods (incl. `CheckForUpgrade` name/signature/day-gate),
`UpgradeInfoDTO {latest, installed, available, url}` (URL = the release page — the manual
escape hatch), the 8 existing events, internal/domain, internal/shell, prompts, docs/00–03.

## 5. Swap mechanics (`internal/updater`)

1. `Apply` refuses unless a VERIFIED staged marker exists (`pending-swap.json`: version, asset,
   archive sha256, unpacked dir, attempts, `autoApplyOnStart`). The staged archive is re-hashed
   against the recorded sha256 before anything moves.
2. The running exe is renamed to `<exe-name>.old-<yyyyMMdd-HHmmss>` (Windows permits renaming a
   loaded image). The new `gconverter.exe` is then written to the ORIGINAL path.
3. Every payload file is copied staging→app-folder via temp-file + rename, with per-file backups
   in `<staging>\backup\`. Any failure rolls ALL of it back (restore overwritten files, delete
   newly created ones, rename the old exe back) and leaves the update staged for a retry.
4. Success: staging folder cleared, marker deleted, the diagnostics log flushed, the new binary
   spawned DETACHED (no CLI args — a restart opens the normal GUI, never a replayed batch) and
   `os.Exit(0)` runs. The relaunched instance's startup (`upgradeMaintenance`) deletes the
   `.old-*` remnant once the dying process released it.

**Deferred swap (locked exe).** If the rename fails (another instance, AV transient lock), the
marker flips `autoApplyOnStart: true` and the UI says the update finishes at next startup. On
every startup `TryDeferredApply` retries; after 3 failed startup attempts it stops retrying
automatically (the Upgrade page still offers Update/Open release page). This is a STAGING-MARKER
mechanism — NOT the legacy install-on-exit chain: the install runs at the START of the next
session from a fully verified, hash-checked staging folder, with rollback, and never depends on
an exit handler doing work (the legacy A1/A2 defects were exit-time nulls/races).

**Not writable (Program Files case).** A non-writable app folder (ACL, read-only OneDrive
placeholder) fails fast BEFORE the rename with an error naming the folder and pointing at the
release page; the status enters `error` and the Upgrade page always shows
**Open release page** as the handoff — the old manual-download flow remains the escape hatch.

## 6. UI flow (`frontend/src/views/UpgradeView.tsx`)

Check → versions + `UpgradeAvailable` banner → download section (archive size from the manifest,
checksum-state line, explicit acknowledgement checkbox) → **Download update (N MB)** → progress
bar + bytes + **Cancel download** → staged notice + **Restart and update to X.Y.Z** + the
"app will close and restart" warning → swapping notice. Errors inline (red box), the cannot-check
state renders as a neutral notice (404 vs generic), and **Open release page** is always present
when an update exists. The legacy strings that promised "installed once you exit GConverter"
(`DownloadAndInstallButtonTitle/Description`) are NO LONGER rendered — the honest flow replaced
them (catalog keys stay frozen in `frontend/src/i18n/catalog.ts` + the 28 locale JSONs; new UI
strings live in `uiCatalog.ts`, en+th).

## 7. Publishing the FIRST release (feed enablement steps)

The feed works the moment a GitHub release exists. Until then every check honestly shows
"no GitHub release has been published yet" (verified live: API answers 404 today).

1. Build the artifacts (see README → Building from source) from the tagged source.
2. Create the folder `GConverter-2.2.2-win64\` containing `gconverter.exe`,
   `gconverter-launcher.exe`, `ffmpeg.exe`, `ffmpeg-LICENSE.txt`, `LICENSE.md`, `README.md`,
   `THIRD_PARTY.md` (the portable layout).
3. Zip the FOLDER → `GConverter-2.2.2-win64.zip`.
4. `sha256sum GConverter-2.2.2-win64.zip` (or `Get-FileHash`) → write `checksums.txt` with the
   single line `<hash>  GConverter-2.2.2-win64.zip`.
5. On github.com/apkgap/GConverter: Draft new release → tag **`v2.2.2`** → attach BOTH files →
   Publish.
6. For future versions repeat with the new tag; keep exe naming (`gconverter.exe`) and bump the
   embedded version (`internal/ipc/cli.go` VersionMajor/Minor/Patch + `wails.json`/
   `build/windows/info.json`) in the release commit, otherwise self-updated builds keep reporting
   the old version and the banner stays visible (documented release-process rule).

## 8. Tests (all hermetic — httptest fakes + temp dirs, zero real network)

`internal/updater`: feed parse (newer/equal/older/404/garbage/multi-asset/digest fallback/
checksums precedence), confirm gate, download→verify→stage happy path + state ordering, sha
mismatch rejection (staging cleaned), traversal-attack zip rejection, cancel safety (partials
deleted, idle state), 10 Hz throttle behavior, swap simulation in a temp app folder with dummy
exe (rename + extract + verify + settings-survive + relaunch/exit recorded), deferred-swap path
when the rename is blocked + startup adoption of the marker + 3-attempt give-up, rollback on copy
failure, stale-marker discard, unwritable-folder handoff, cleanup remnant sweep. Root `app_test.go`:
feed → DTO mapping, cannot-check state, bound gate + queue guard + apply through the App boundary.
Live probe (opt-in): `GCONVERTER_LIVE_FEED=1 go test -count=1 -run TestLiveFeed ./internal/updater/`.
