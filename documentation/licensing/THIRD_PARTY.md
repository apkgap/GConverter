# Third-Party Components & Licenses

GConverter is free software licensed under **GPL-3.0-or-later** (see `documentation/licensing/LICENSE.md`).
It is a port of [File Converter](https://github.com/Tichau/FileConverter) by Adrien Allard
(GPL-3.0) — the conversion logic, preset catalog and settings schema originate from that
codebase and remain GPL-3.0 derivative work.

## Code & libraries (linked / bundled at build time)

| Component | License | Used for |
|---|---|---|
| File Converter (Tichau) — source logic ported | GPL-3.0 | conversion engine parity, presets, settings v4 schema |
| github.com/wailsapp/wails/v2 | MIT | desktop app framework |
| React 18, ReactDOM | MIT | UI |
| Zustand | MIT | state stores |
| @tanstack/react-virtual | MIT | virtualized job list |
| lucide-react | ISC | icons |
| Vite 5, @vitejs/plugin-react | MIT | frontend build |
| Tailwind CSS 3, PostCSS, Autoprefixer | MIT | styling |
| golang.org/x/sys, golang.org/x/image | BSD-3-Clause | Windows APIs, image codecs |
| TypeScript | Apache-2.0 | frontend type system |

## External media middlewares (ffmpeg bundled, Ghostscript fetched on demand)

Release plan: `documentation/development/MIDDLEWARE_PLAN.md`.

| Component | License | Distribution | Notes |
|---|---|---|---|
| FFmpeg | **GPL-3.0** (gyan.dev essentials builds — x264/x265 linked, so not LGPL) | **bundled inside the release zip** as `ffmpeg\ffmpeg.exe` (8.0.1, sha256 `5af82a0d4fe2b9eae211b967332ea97edfc51c6b328ca35b827e73eac560dc0d`, 99,264,000 B; the vendor LICENSE ships beside it). An optional user-confirmed on-demand install (9.1-essentials, sha256-pinned) uses the same downloader. | audio/video/webp/avif/gif conversion; <https://ffmpeg.org/download.html> |
| Ghostscript | **AGPL-3.0** or commercial | **NOT shipped in the zip** — downloaded only after an explicit user confirmation into the user's own folder (`%LOCALAPPDATA%\GConverter\middleware`) from the project-pinned mirror (10.02.1 `gswin64c.exe` + `gsdll64.dll`, archive + per-file sha256 pins in `internal/mwmanager/manifest.go`). | PDF rasterization; obtain from <https://ghostscript.com/download.html> |

Neither binary is embedded in the GConverter executable (no `go:embed` middleware bytes — QA
report audit). ffmpeg is bundled as a **separate file inside the archive** with its own GPL
LICENSE and a written source offer to its build site; this keeps our GPL-3.0 work distributable
while honouring GPL/AGPL obligations for the aggregates. Ghostscript stays out of our
distribution entirely: the user fetches it themselves, the AGPL § 6 source offer for the mirrored repack
is linked from the mirror release, and no admin rights are ever required for either path.

## Preset data

Default preset catalog (`assets/Settings.default.xml`, 76 presets) derives from
File Converter upstream and is GPL-3.0. UI string catalogs are translated works of
upstream `Resources.*.resx` (GPL-3.0), with added Thai authored for this project.
