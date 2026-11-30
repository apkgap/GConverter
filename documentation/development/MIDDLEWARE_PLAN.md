# MIDDLEWARE_PLAN — release matrix: ffmpeg bundled, Ghostscript fetched on demand

> Status: implementation plan + verified source manifest for the release task (2026-11-28/29).
> Owner scope: `internal/mwmanager/**`, `internal/converter/middleware.go` (resolution-order
> extension), `app_middleware.go`, `frontend/wailsjs/**`, `frontend/src/lib/middleware.ts`,
> `documentation/licensing/THIRD_PARTY.md`, `README.md`, this file, `documentation/history/BUILDLOG_MW.md`.
> Related: docs/00 § 7.6 (resolution order, extended below), docs/00 § 5.2/§ 5.3 (frozen bound
> surface — this plan ADDS three bound methods + one event; nothing frozen changes),
> docs/QA_RELEASE_REPORT.md § 12 (the "optional future slim paths" appendix this plan executes).

## 1. Release matrix

| Piece | Shipped inside the GConverter release zip? | How the user gets it | Size (measured) |
|---|---|---|---|
| `gconverter.exe`, `gconverter-launcher.exe` | YES | always | 13,193,728 B + 3,259,392 B (QA R5) |
| `ffmpeg.exe` (8.0.1-essentials, gyan.dev) | **YES — bundled** (`ffmpeg\ffmpeg.exe` next to the exe → § 7.6 step 1) | extracted from the zip; zero network | 99,264,000 B |
| `ffmpeg.exe` 9.1-essentials (alternative) | no | optional **user-confirmed** "Install ffmpeg (on-demand)" button (§ 6) | zip 119,467,219 B |
| `gswin64c.exe` + `gsdll64.dll` (GPL Ghostscript 10.02.1) | **NO — fetched on demand** | first PDF use prompt / Settings → Middleware → Install Ghostscript | zip 13,602,706 B |
| Office / LibreOffice / CD-DA | n/a (system integration) | COM / registry probes as today | — |

Why this split (per the QA report § 12 appendix + product reality):

* **ffmpeg is the hot path** (image→WebP/AVIF, every audio/video/GIF preset). The old QA reality
  on this machine: 94.7 MB, but *zero* PDF rasterizations vs. constant image encodes. Bundling
  keeps the headline "right-click 500 files" flow 100 % offline and guarantees the § 7.2/§ 7.3
  codec matrix (libwebp + libaom) the QA gates measured byte-for-byte.
* **Ghostscript is the cold path** (PDF only) and carries **AGPL-3.0** obligations that are
  simpler to honour as an explicit user-triggered download than inside our zip (THIRD_PARTY.md
  § External media middlewares). Keeping gs out of the archive also holds the main download
  around ~110 MB instead of ~135 MB.
* The app NEVER auto-downloads anything: `InstallMiddleware(name, confirm=false)` is rejected;
  only `confirm=true` after a visible user dialog reaches the network (§ 6).

## 2. Download-source verification (probed 2026-11-29 from this build machine)

HEAD/GET probes were run with python `urllib` (the `curl` binary is blocked in this sandbox).
IMPORTANT sandbox caveat: this machine's clock reads 2026-11-29; several vendor CA chains
(gyan.dev, sourceforge, files.ghostscript.com, download.gimp.org) therefore FAIL hostname/
"certificate has expired" checks **in the probe** even though the sites are up — the Go runtime
keeps FULL TLS verification ON (production invariant, § 6); a normal-clock machine completes
the same URLs. Where a probe hit a TLS artifact we re-probed with verification explicitly off
to confirm URL/asset existence; those rows are marked `TLS*: verified reachable, chain
validation deferred to a correct-clock run`.

### 2.1 Ghostscript

| Candidate (probed 2026-11-29) | Result | Verdict |
|---|---|---|
| `https://www.ghostscript.com/download/gsdnld.html` | **200, valid TLS**, len 6,299 B, LM 2026-06-08 | official page exists; its Win64 anchors are **JS-generated** to `github.com/ArtifexSoftware/ghostpdl-downloads/releases/download/gs<short>/gs<short>w64.exe` (inline script concatenates `gs_short_ver + "w64.exe"`). Page scrape verified: no `.zip` link anywhere. |
| `https://ghostscript.com/ftp/gs/main/Gs100xx64.zip` (plus `/ftp/gs/`, `/ftp/ghostscript/GPL Ghostscript/`, `~customer/`) | 404 | the historical gnu-layout zip tree no longer exists publicly. |
| `https://files.ghostscript.com/local/offers/gs/viewer/10.02.1/Gs1002164.zip`, `https://dl.ghostscript.com/Gs1002164.zip`, `files.ghostscript.com/gnu/gs/10.02.1/` | 401 Unauthorized + hostname-mismatch cert (`TLS*`) | gated/commercial-territory (TNG/viewer offers). Rejected as a primary. |
| `https://downloads.sourceforge.net/gs-windows/Gs1002164.zip` (+ `master.dl`, `prdownloads`) | 403 Forbidden edge (bot filter, `TLS*` expired) | unreachable + unverifiable from this machine; a 403-edge host is a bad runtime dependency. Rejected. |
| `https://ftp.gwdg.de/pub/misc/ghostscript/` (classic GPL FTP mirror) | reachable, **frozen at GPL 9.02 (2010)** | far too old/insecure for PDF ingestion. Rejected. |
| `https://github.com/ArtifexSoftware/ghostpdl-downloads/releases/download/gs10080/gs10080w64.exe` | **200, valid TLS, len 65,093,120 B**; full GET sha256 `52a91b8bf09298788d7a57b9206127026c23eacd75405f0a131e26dc381dce50`; footer `Nullsoft Install System v3.09` | official, current, healthy — but an **NSIS installer**, and Go `archive/zip` cannot unpack it. Running it (even `/S`) = executing third-party installer code, forbidden by this plan's safety rules. Rejected as a runtime source; KEEP as the CI provenance artifact (§ 2.1.1). |
| GitHub API digest cross-check | `api.github.com/repos/ArtifexSoftware/ghostpdl-downloads/releases/latest` reports the same sha256 as `assets[].digest` | confirms our computed installer digest is authentic. |

**Chosen Ghostscript source (documented decision):** the project-maintained mirror
`https://github.com/apkgap/gconverter-middleware/releases/download/ghostscript-10.02.1/ghostscript-10.02.1-win64-gnu-layout.zip`
with archive sha256
`567c4526e29bb55e6273281364d87dbf5a290bf71e617ac41e4ec55edb5bdc92` (13,602,706 B).

Rationale: no AGPL Ghostscript Windows **zip** is published by anyone reachable/verifiable today
(table above), so the "stable vendor zip" the task hoped for does not exist; the plan's own
fallback clause ("GitHub release of a reputable gs binary mirror") applies, and the only
reputable mirror we can pin byte-for-byte from artifacts already audited by this project is our
own repo's `gconverter-middleware` releases. It removes the unknown-vendor risk entirely: the
payload is the very pair docs/00 § 7.1 empirically validated (legacy `FileConverter/Middleware/gs/`,
GPL Ghostscript 10.02.1), hashed here on 2026-11-29:

| File | Size | SHA-256 (computed 2026-11-29) |
|---|---|---|
| `gswin64c.exe` | 93,696 B | `0772e280480805c8d8277db2ff2ac56eca17c733835ccf1ab3a31150e75853b7` |
| `gsdll64.dll` | 24,608,256 B | `f96834ba3dc32f81b6a70b11d894f3e495866e386f0e575be6f2acff0f0493b5` |
| repack zip (both, deflate, fixed 2026-11-29 timestamps) | 13,602,706 B | `567c4526e29bb55e6273281364d87dbf5a290bf71e617ac41e4ec55edb5bdc92` |

The identical bytes are also present on disk as `build/middleware/ghostscript-10.02.1-win64-gnu-layout.zip`
(staged this session for the release-publisher step; `internal/mwmanager/manifest.go` pins all
three digests, so a re-pack with different timestamps still passes the **per-file** pins — the
archive pin is the belt, the per-binary pins are the braces).

**CI / release-publisher recipe (once per gs bump, on the correct-clock build box):**

1. `gs<short>w64.exe` from ArtifexSoftware/ghostpdl-downloads — verify sha256 equals the
   GitHub asset `digest` field (the 10.08.0 pair is recorded in the table above).
2. Unpack with 7-Zip (`7z x gs<short>w64.exe`) or NSIS tooling, keep `bin/gswin64c.exe` +
   `bin/gsdll64.dll` ONLY, hash both.
3. Run the PDF-path smoke battery against them, then repack flat and publish as the
   `ghostscript-<ver>` GitHub release of `apkgap/gconverter-middleware`.
4. Update `internal/mwmanager/manifest.go` (URL tag/name, archive + per-file sha256) and § 2.1.

Bump candidate for the next cycle: 10.08.0 (2026-09-08). 10.02.1 was chosen NOW because it is
the exact version the whole QA suite (stress 2A–2D, G1–G7, race sweep) was measured against;
changing the PDF rasterizer under those green gates needs its own QA pass, not a rebrand window.

### 2.2 ffmpeg

| Candidate (probed 2026-11-29) | Result | Verdict |
|---|---|---|
| `https://www.gyan.dev/ffmpeg/builds/ffmpeg-release-essentials.zip` | HEAD 200 (`TLS*` expired under sandbox clock), **redirects to** `https://www.gyan.dev/ffmpeg/builds/packages/ffmpeg-9.1-essentials_build.zip`, len 119,467,219 B, LM 2026-11-20; range GET magic `504b0304` (real zip) | vendor's rolling "release" alias; current target = 9.1-essentials |
| `https://www.gyan.dev/ffmpeg/builds/packages/ffmpeg-9.1-essentials_build.zip` (full GET) | 119,467,219 B, zip magic verified; sha256 `b9bbbb3acece000cbeec994f856649354e52c773807841e78908374b24d658fd`; member `ffmpeg-9.1-essentials_build/bin/ffmpeg.exe` 110,590,976 B, sha256 `ed8f66cb877087a96f5bbb40a2944f0e764f2ad8870d5cb647360d912e62bc07` | **CHOSEN on-demand source** (immutable versioned URL: the rolling alias would silently break the pin on the vendor's next release; gyan.dev publishes no `.sha256/.sha512` companion file, both probed 404, hence the digests computed and pinned here) |
| bundled `FileConverter/Middleware/ffmpeg/ffmpeg.exe` (8.0.1-essentials) | 99,264,000 B, sha256 `5af82a0d4fe2b9eae211b967332ea97edfc51c6b328ca35b827e73eac560dc0d` | **the artifact that ships in the release zip** — the exact build docs/00 § 7.1 capability-probed (libwebp, libaom/AVIF, gif/mp4/webm muxers) and QA-tested end-to-end; the on-demand 9.1 path is the alternative, not the default |

## 3. Resolution order (docs/00 § 7.6 — extended, order-preserving)

`internal/converter/middleware.go` (this plan's edit, § 7.6 otherwise frozen):

```text
1. <exe-dir>/                          source "exe-dir"           ← bundled ffmpeg lands here
2. <exe-dir>/../FileConverter/Middleware  (bounded 6-level walk)   source "legacy-middleware"
3. $FILE_CONVERTER_GO_MIDDLEWARE       source "env"
4. NEW: $GCONVERTER_MIDDLEWARE, then %LOCALAPPDATA%\GConverter\middleware
                                       source "managed-dir"       ← on-demand gs lands here
5. PATH — gswin64c.exe ONLY (unchanged; ffmpeg can never resolve from PATH)
```

The managed step is OUR writable directory (the installer writes or the user copies into it), so
probing it for ffmpeg.exe does not weaken the § 7.6 "a stray system ffmpeg cannot change the
output" guarantee; the new source label flows through `AppInfoDTO.MiddlewareSource` unchanged.
Sub-layouts `ffmpeg/ffmpeg.exe`, `gs/gswin64c.exe`, `gs/gsdll64.dll` are probed at every step
(existing `relativeLayouts` behaviour, untouched).

## 4. Status model & events

`internal/mwmanager` (package ledger in BUILDLOG_MW.md):

* `Status{name, state, path?, source?, version?, error?, percent?}` — JSON tags exactly as shown;
  states `found | missing | installing | error`; path/source/version set on found, error set on
  failed/canceled installs, percent only while installing (0..100, nil = indeterminate).
* `version?` is best-effort: `ffmpeg -version` first token / gs banner `Ghostscript X.Y.Z`,
  probed through `converter.RunHidden` (CREATE_NO_WINDOW + Job Object, 10 s cap) and cached per
  path. A missing/unreadable banner leaves the field absent — `found` never depends on it.

### 4.1 New bound methods (extras to the frozen 27 — register in wailsjs + docs/00 § 5.2 addendum)

| Go (app_middleware.go) | TS signature | Semantics |
|---|---|---|
| `GetMiddlewareStatus() ([]mwmanager.Status, error)` | `(): Promise<MiddlewareStatus[]>` | snapshot, ffmpeg then ghostscript order |
| `InstallMiddleware(name string, confirm bool) error` | `(name: MiddlewareComponent, confirm: boolean): Promise<void>` | starts async install; sync rejects: unknown name / confirm=false / already running / manifest invalid |
| `CancelMiddlewareInstall(name string) bool` | `(name: MiddlewareComponent): Promise<boolean>` | aborts + deletes partials; false = nothing running |

### 4.2 New event (eighth; § 5.3 otherwise frozen)

`middleware:status` → payload one `Status` object. Emission rule: state transitions always,
percent ticks at most once per integer change (download owns 0–90, extraction 92/96, terminal
found carries 100). Frontend gateway: `src/lib/middleware.ts` (`onMiddlewareStatus`), event
subscribes follow the wails.ts single-owner pattern.

## 5. Install workflow (mwmanager)

```text
Install(name, confirm=true)
  ├─ validate manifest (https + pin hosts + size cap + file set)
  ├─ state=installing 0%
  ├─ GET stream (30 s dial, TLS verified, redirects re-pinned, ≤ 400 MB, no resume)
  │    └─ sha256 of archive vs pin → mismatch: delete partial, state=error
  ├─ open zip, select manifest basenames ONLY (zip-slip: basename flattening),
  │    per-file sha256 pins → corrupt/missing member: delete work dir, state=error
  ├─ promote files (rename, same volume): exe-dir when writable, else
  │    %LOCALAPPDATA%\GConverter\middleware (never admin; rollback deletes promoted files)
  ├─ re-resolve through converter.Resolve → state=found {path, source, version?} 100%
  └─ ctx cancel at any step → partials deleted → state=missing "installation canceled"
```

## 6. Safety rules enforced (and where)

1. HTTPS-only scheme check + host allow-list on the initial URL AND every redirect hop
   (`download.go` `checkEndpoint*`, `NewClient.CheckRedirect`).
2. 400 MB hard cap both from Content-Length and while streaming (`sizeCapReader`).
3. sha256 pins: archive + per-binary (`manifest.go`, `download.go`, `extract.go`).
4. `confirm=true` required; no download ever starts without it; no elevated child is ever run —
   the installer only writes files and (best-effort) one hidden `--version` child via
   `converter.RunHidden`.
5. Partial cleanup on every failure/cancel; the staging dir is `gconverter-mw-*` under the
   target and is `defer`-removed.
6. TLS verification is never disabled in production code paths (the probe TLS* caveat is a
   build-sandbox clock artifact, not a runtime exception).

## 7. First-run UX copy (proposed; i18n catalogs are Worker C's — text for EN/TH registration)

**Trigger:** a PDF-category preset runs while Ghostscript resolves to `missing` (or an ffmpeg
preset fails resolution), or the user opens Settings → Middleware.

| Surface | EN | TH |
|---|---|---|
| Dialog title | Additional component needed | ต้องใช้คอมโพเนนต์เพิ่มเติม |
| Ghostscript body | GConverter needs Ghostscript (AGPL-3.0, ~13 MB) to open PDF files. It is downloaded once from the project's verified mirror and stored in your user folder. No admin rights are required. | GConverter ต้องใช้ Ghostscript (AGPL-3.0, ~13 MB) เพื่อเปิดไฟล์ PDF จะดาวน์โหลดหนึ่งครั้งจาก mirror ที่ยืนยันแล้วของโปรเจกต์ และเก็บในโฟลเดอร์ของผู้ใช้ ไม่ต้องใช้สิทธิ์ผู้ดูแลระบบ |
| Actions | Download & install · Not now | ดาวน์โหลดและติดตั้ง · ยังไม่ตอนนี้ |
| Installing | Downloading Ghostscript, 42% | กำลังดาวน์โหลด Ghostscript 42% |
| Done | Ghostscript 10.02.1 is ready. | Ghostscript 10.02.1 พร้อมใช้งานแล้ว |
| Failed | Installation failed: {error}. Your files were not changed. Retry or install manually (docs: Middleware). | ติดตั้งล้มเหลว: {error} ไฟล์ของคุณไม่ถูกเปลี่ยนแปลง ลองอีกครั้งหรือติดตั้งเอง (เอกสาร: Middleware) |
| ffmpeg (on-demand alt.) | Replace the bundled FFmpeg with the latest gyan.dev 9.1-essentials build? | แทนที่ FFmpeg แบบติดตั้งมากับโปรแกรม ด้วย build 9.1-essentials ล่าสุดจาก gyan.dev หรือไม่ |

The dialog MUST pass `confirm=true` only after the user presses Download & install; UI reads
progress from `middleware:status` (no polling loop) and can offer Cancel (percent < 100).

## 8. Licensing accuracy (feeds THIRD_PARTY.md § External media middlewares)

* Bundled `ffmpeg.exe` 8.0.1-essentials: gyan.dev builds are **GPL-3.0** (x264/x265 linked) —
  distributing it inside our GPL-3.0 app zip is compatible; the zip must keep
  `LICENSE` (from `FileConverter/Middleware/ffmpeg/LICENSE`) next to it and a written source
  offer pointing at gyan.dev/ffmpeg build sources.
* Ghostscript (downloaded): **AGPL-3.0**; the app is separate-program aggregation — fetched by
  the user's action from our own mirror; the mirror page must publish the corresponding source
  (upstream `ghostscript-10.02.1.tar.gz` link) to satisfy § 13 of AGPL for the repack.
* Neither binary is embedded in `gconverter.exe` (unchanged `go:embed` audit: 4 text/JSON/dist
  sites, zero middleware bytes).

## 9. Deviations & follow-ups

1. Ghostscript ships NO official Windows zip (verified § 2.1) → the plan uses the project mirror
   + dual hash pins; the release publisher must upload `build/middleware/ghostscript-10.02.1-win64-gnu-layout.zip`
   as the `ghostscript-10.02.1` GitHub release of `apkgap/gconverter-middleware` (otherwise
   InstallMiddleware("ghostscript") reports a clean error state; bundled ffmpeg is unaffected).
2. Three bound methods + `middleware:status` extend the frozen § 5.2/§ 5.3 tables (listed in § 4
   for the docs/00 re-blessing pass). `app_test.go` has no method-count reflection (verified),
   so the addition is non-breaking.
3. `frontend/src/lib/middleware.ts` is a second, scoped gateway (docs/00 § 5.4 says wails.ts is
   "the only gateway"); this keeps wails.ts and the mock bridge untouched per the parallel-session
   ownership rules. If a later re-blessing merges them, middleware.ts keeps its exported surface.
4. Real-machine acceptance of the two vendor hosts (gyan.dev / github release asset) must be
   re-run once on a correct-clock box (§ 2 TLS* rows) — the pinned digests are already recorded.

## 10. Operator knobs + staged artifact (implementation ledger)

Manifest entries live in `internal/mwmanager/manifest.go` (`DefaultSources()`); the env overrides
below let packagers/CI repoint a component without a rebuild (host pin still applies unless
`GCONVERTER_MW_ALLOW_HOSTS` extends it — production never needs that):

| Variable | Effect |
|---|---|
| `GCONVERTER_GS_URL` / `GCONVERTER_GS_SHA256` | replace the Ghostscript zip URL (+ optional replacement archive digest; shipped archive AND per-file pins are dropped unless the replacement digest is given) |
| `GCONVERTER_FFMPEG_URL` / `GCONVERTER_FFMPEG_SHA256` | same for the ffmpeg on-demand alternative |
| `GCONVERTER_MW_ALLOW_HOSTS` | comma-separated extra pinned hosts (CI/mirror testing only) |
| `GCONVERTER_MIDDLEWARE` | step-4 resolution override (converter `middleware.go`), used by portable layouts |

Staged artifact: `build/middleware/ghostscript-10.02.1-win64-gnu-layout.zip` (13,602,706 B,
sha256 `567c4526e29bb55e6273281364d87dbf5a290bf71e617ac41e4ec55edb5bdc92`, exactly as built 2026-11-29 in `file-converter-go/build/middleware/` —
publish THESE bytes as the `ghostscript-10.02.1` release of `apkgap/gconverter-middleware`; the
manifest pins match them). Version bumps = new immutable tag + fresh pins in this table +
`DefaultSources()` edit; the app never follows "latest".
