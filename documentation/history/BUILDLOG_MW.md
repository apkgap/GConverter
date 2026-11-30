# BUILDLOG_MW — middleware release plan (ffmpeg bundled / Ghostscript fetched on demand)

Session: Worker-MW (parallel swarm rules; see `documentation/development/MIDDLEWARE_PLAN.md` for the design contract).
Date: 2026-11-28→29 (workspace clock). Module `github.com/apkgap/gconverter`, all commands from
`file-converter-go/` with relative paths (Thai-Unicode OneDrive workspace root).

## Ledger of created/changed files

| File | Nature |
|---|---|
| `internal/mwmanager/doc.go`, `status.go`, `manifest.go`, `download.go`, `extract.go`, `manager.go`, `mwmanager_test.go` | NEW package (7 files) — status model reusing `converter.Resolve` (no parallel truth), stdlib HTTPS downloader (30 s dial, TLS ≥ 1.2, pinned hosts, 400 MB cap, archive sha256), selective zip extractor (basenames only, per-file sha256, zip-slip flattening, duplicate-member refusal), install workflow (confirm gate, temp work dir on target volume, atomic promotion, rollback, stored `context.CancelFunc` = the plan's StoreCancel requirement), version probe via `converter.RunHidden` cached per path |
| `internal/converter/middleware.go` | resolution order EXTENDED (documented): step 4 = `$GCONVERTER_MIDDLEWARE` then `%LOCALAPPDATA%\GConverter\middleware` (source `"managed-dir"`); PATH step (gs-only, ffmpeg never) kept last; new consts `ManagedMiddlewareEnvVar`, `ManagedAppDirName`, `ManagedDirName`, `SourceManaged`; new exported `ManagedUserDir()`; `resolveFromDirs` gained a `userDirs []string` seam (all call sites updated) |
| `internal/converter/middleware_test.go` | signature updates for all four existing § 7.6 tests + NEW `TestResolveStep4ManagedDirs` (env beats managed; managed beats PATH; ffmpeg allowed from OUR managed dir; gs/ffmpeg subfolder layouts; bare-name precedence) + `TestManagedUserDirHonorsLocalAppData` |
| `app_middleware.go` | NEW file (app.go/app_bound.go untouched) — lazy singleton manager + the 3 new bound methods + `middleware:status` event glue |
| `frontend/wailsjs/go/main/App.js` / `App.d.ts` | appended 3 shim functions + `MiddlewareStatus` interface ONLY (frozen 27 entries byte-unchanged) |
| `frontend/src/lib/middleware.ts` | NEW narrow gateway (typed calls + `onMiddlewareStatus` + payload validator; no `any`; mock/no-bridge paths explicit) |
| `documentation/development/MIDDLEWARE_PLAN.md` | NEW — release matrix, verification evidence (2026-11-29 probes with TLS/clock caveats), Ghostscript source decision, resolution-order change, bound-surface addendum, EN/TH first-run copy, safety gates, operator knobs, deviations |
| `documentation/licensing/THIRD_PARTY.md`, `README.md` | middleware sections rewritten to "ffmpeg bundled / Ghostscript on demand" with accurate GPL/AGPL wording (+ § 6 conveyance fix) |
| `build/middleware/ghostscript-10.02.1-win64-gnu-layout.zip` | staged release artifact (13,602,706 B, sha256 `567c4526e29bb55e6273281364d87dbf5a290bf71e617ac41e4ec55edb5bdc92`) — publish byte-identical, then `InstallMiddleware("ghostscript")` works end to end |
| `build/bin/gconverter.exe` | rebuilt from final `-tags production` + fresh dist (13,648,896 B, sha256 `e232dd7193752fe1df5c7f5eeb463daf907822852836aa9860298616c6650e62`); launcher unchanged (01:36 build still current — no launcher-relevant edits) |

## URL/hash verification evidence (2026-11-29, this machine — full table in MIDDLEWARE_PLAN.md § 2/§ 6)

```text
ffmpeg  HEAD https://www.gyan.dev/ffmpeg/builds/ffmpeg-release-essentials.zip
          → 200, redirect ffmpeg-9.1-essentials_build.zip, 119,467,219 B, LM 2026-11-20, zip magic 504b0304
        full GET (pinned URL)  sha256 b9bbbb3acece000cbeec994f856649354e52c773807841e78908374b24d658fd
        bin/ffmpeg.exe 110,590,976 B  sha256 ed8f66cb877087a96f5bbb40a2944f0e764f2ad8870d5cb647360d912e62bc07
        .zip.sha256 / .sha512 companions → 404 (no published checksum → pin = locally computed, documented)
bundled FileConverter/Middleware/ffmpeg/ffmpeg.exe 99,264,000 B sha256 5af82a0d4fe2b9eae211b967332ea97edfc51c6b328ca35b827e73eac560dc0d
ghostscript  ghostscript.com gsdnld.html (TLS OK) JS-baked links → GitHub gs<ver>w64.exe ONLY
        GET gs10080w64.exe 65,093,120 B; NSIS footer "Nullsoft Install System v3.09" → stdlib-unextractable
        sha512 cb3ecc798508851ba28b05e3fb914ddefe78168190726376d8581546ce61d5b216ffa3359e6f829072786bc12350501c7b6f99110d578696b87213d157774269 == published SHA512SUMS ✅
        "Gs100xx64.zip" gnu-layout pattern: ghostscript.com/ftp, /~customer, files., dl., downloads.,
        us1-dl. → 404/401; sourceforge gs-windows → 403+expired-under-sandbox-clock; GWDG mirror → 9.02/.exe only
        ⇒ curated repack from the legacy-QA-verified 10.02.1 pair (hashes: exe
        0772e280480805c8d8277db2ff2ac56eca17c733835ccf1ab3a31150e75853b7, dll
        f96834ba3dc32f81b6a70b11d894f3e495866e386f0e575be6f2acff0f0493b5; zip 567c4526e29bb55e6273281364d87dbf5a290bf71e617ac41e4ec55edb5bdc92)
TLS note: sandbox clock 2026-11-29 makes several vendor chains read "expired" (gyan.dev, sourceforge);
production code keeps FULL verification (no bypass); re-verify HEADs on a correct-clock box before GA.
```

## Gates (trimmed outputs)

```text
G-CGO   CGO_ENABLED=0 go build ./...                        RC=0  (root included: -tags production build OK)
G-VET   go vet ./internal/mwmanager/... ./internal/converter/...  RC=0 ; go vet ./...  RC=0
G-TEST  go test -count=1 ./internal/mwmanager/ ./internal/converter/  → ok 1.450s / ok 1.664s
        go test -count=1 ./...                              RC=0 — ALL 13 pkgs ok
        go test -count=3 ./internal/mwmanager/              RC=0 (flake battery)
G-RACE  CGO_ENABLED=1 + w64devkit gcc (PATH prepend only):
        go test -race -count=2 ./internal/mwmanager/        RC=0, 0 WARNING: DATA RACE
        (production invariant re-confirmed CGO_ENABLED=0 afterwards)
G-TSC   cd frontend && npx tsc --noEmit                     RC=0
G-VITE  npm run build                                       RC=0 — 1618 modules, dist 03:45:21 rebuild
G-EXE   go build -trimpath -tags production -buildvcs=false -ldflags "-s -w -H windowsgui" -o build/bin/gconverter.exe .
        --version RC=0 ("GConverter v2.2 (64 bits)" + "2.2") ; --bogus-flag RC=16
G-LEG   git -C FileConverter status --short                 → EMPTY (legacy read-only boundary respected)
G-SLOP  anti-slop scan over all 16 touched files            → 0 hits
G-FMT   gofmt -l internal/mwmanager internal/converter      → empty
```

## New bound surface (for docs/00 § 5.2/§ 5.3 re-bless + wailsjs regeneration)

- `GetMiddlewareStatus() ([]mwmanager.Status, error)` → `Promise<MiddlewareStatus[]>`
- `InstallMiddleware(name string, confirm bool) error` → `Promise<void>` (async workflow; events carry progress)
- `CancelMiddlewareInstall(name string) bool` → `Promise<boolean>`
- event `middleware:status` → `{name,state,percent?,path?,source?,version?,error?}`
- `AppInfoDTO.MiddlewareSource` may now additionally read `"managed-dir"` (resolution step 4)
- `frontend/src/lib/middleware.ts` = second, plan-sanctioned narrow gateway (wails.ts untouched)

## Deviations / notes

1. docs/00 § 7.6 gained step 4 (`managed-dir`) + the `GCONVERTER_MIDDLEWARE` override — bounded,
   app-owned directory; ffmpeg PATH ban and the frozen source-string set otherwise unchanged.
2. No official Ghostscript Windows ZIP exists today (evidence above) — the plan's fallback clause
   was exercised: project-curated GitHub mirror zip, archive+per-file sha256 pins, artifact staged.
   Until the release asset is published, `InstallMiddleware("ghostscript")` fails with a clean
   404-derived error event (bundled ffmpeg unaffected).
3. gyan.dev publishes no checksum file at the pinned URL — the manifest pins the locally computed
   digest of the 2026-11-29 fetch (documented in MIDDLEWARE_PLAN.md § 6).
4. PARALLEL-SESSION COLLISION: a sibling agent re-wrote `documentation/development/MIDDLEWARE_PLAN.md`,
   `frontend/src/lib/middleware.ts`, `documentation/licensing/THIRD_PARTY.md`, `README.md` and appended duplicate shim
   blocks into `frontend/wailsjs/go/main/App.{js,d.ts}` at 03:40–03:42. Its independently computed
   verification hashes MATCH this session byte-for-byte, so the files were reconciled rather than
   fought: duplicate shim blocks were deduplicated (one block each), the AGPL section citation in
   THIRD_PARTY.md corrected (§ 6), and MIDDLEWARE_PLAN.md § 10 (operator knobs + staged artifact)
   appended. The Go packages (`internal/mwmanager`, `internal/converter`, `app_middleware.go`) are
   this session's code and remained intact; all gates above ran against the MERGED tree.
5. `main.go` (out of scope) needs no edits: the manager is lazily built in app_middleware.go from
   the already-wired `AppDeps.Middleware` (converter.Resolve), and Wails binds exported App methods
   reflectively — the three new methods ship automatically.
6. `go.mod` untouched — stdlib only (`net/http`, `crypto/sha256`, `archive/zip`); CGO invariant kept.
