# GConverter vs File Converter — 1-Page Summary

**Same job, different machinery.** Both convert files from the Windows right-click menu
using ffmpeg under the hood. GConverter is a GPL-3.0 port of File Converter rebuilt on
Go + Wails + React — and the rewrite changed what it's *good at*.

## Where GConverter wins

| | File Converter (C#, 2014) | GConverter (Go, 2026) |
|---|---|---|
| **500-file right-click** | Explorer splits it into several processes fighting over the queue | One window, one queue, 150 ms coalescer — proven at 550 files |
| **Cancel / crash** | Child ffmpeg can linger, partial files left behind | Job Objects kill every child in ~0.5 s, zero leftovers |
| **Install** | COM DLL + RegAsm, needs admin, DLL locks Explorer | Registry verbs, no admin, uninstall touches only its own keys |
| **Windows 11 menu** | Hidden behind "Show more options" | Native new-menu shape (16-item balanced cascade) |
| **Output-name safety** | Two processes can pick the same name → collision | Mutex-reserved names, zero collisions under burst |
| **Timestamps** | Best-effort | UTC creation/access/write cloned, verified on 550/550 files |
| **Footprint** | ~130 MB installer | 13 MB app; full zip with ffmpeg = 40 MB; Ghostscript on demand |
| **Testing** | None | ~250 tests, race-detector green, real-binary stress suite |
| **Known bugs fixed** | — | 8 upstream bugs (Excel sheets, AVIF preset, dropped jobs, dead updater, Urdu locale, …) |
| **Languages** | 24 | 28 incl. **Thai** |

## Where File Converter still wins

- **Per-image speed** — Magick.NET encodes in-process; GConverter spawns ffmpeg per file
  (~200 ms overhead). Fix is planned (batch-fan, optional ImageMagick engine).
- **Exotic inputs** — `xcf`, RAW (`cr2`/`dng`), `heic`, `svg` decode only via Magick.NET;
  GConverter declares them unsupported gaps today.
- **Idle RAM** — WebView2 (~100 MB UI overhead) vs lean WPF.

## One-liner

> For single small files, the original is fine. For real work — hundreds of files,
> reliability, clean install/uninstall, and a queue you can trust — GConverter is the
> better tool, and it's proven, not promised: every claim above has a test behind it.

*Full evidence: `documentation/reports/COMPARISON_VS_LEGACY.md` · `documentation/reports/QA_RELEASE_REPORT.md`*
