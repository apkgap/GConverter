# GConverter

[![Go 1.22+](https://img.shields.io/badge/Go-1.22%2B-007D9C?style=flat&logo=go&logoColor=white)](https://go.dev/)
[![Wails v2](https://img.shields.io/badge/Wails-v2-BA3147?style=flat)](https://wails.io/)
[![React 18](https://img.shields.io/badge/React-18-61DAFB?style=flat&logo=react&logoColor=61DAFB)](https://react.dev/)
[![TypeScript 5.6](https://img.shields.io/badge/TypeScript-5.6-3178C6?style=flat&logo=typescript&logoColor=white)](https://www.typescriptlang.org/)
[![Tailwind CSS 3](https://img.shields.io/badge/Tailwind%20CSS-3-0E7490?style=flat&logo=tailwindcss&logoColor=white)](https://tailwindcss.com/)

A modernized port of **File Converter** to **Go + Wails v2 + React**, for Windows 10/11 x64.
Convert images, audio, video, PDFs, Office documents and more straight from the Explorer
right-click menu — including 500+ file batches in one queue.

Free to use and redistribute under **GPL-3.0-or-later**. See the [license](documentation/licensing/LICENSE.md) and [third-party notices](documentation/licensing/THIRD_PARTY.md).

Why switch from the original? The one-page answer: [`documentation/reports/COMPARISON_1PAGE.md`](documentation/reports/COMPARISON_1PAGE.md)
(full evidence: `documentation/reports/COMPARISON_VS_LEGACY.md` + `documentation/reports/QA_RELEASE_REPORT.md`).

## Documentation

[Browse documentation by category](documentation/INDEX.md).

## คู่มือใช้งาน GConverter บน Windows

ตัวอย่างในคู่มือนี้ใช้ภาพ `sample-logo.png` และพรีเซ็ต `To Webp` เพื่อแปลงเป็น `sample-logo.webp` ภาพจากสาขา `dev` มีทั้งภาพจากแอป Windows และภาพพรีวิวหน้าแก้พรีเซ็ต

### 1. เปิดคิวและเลือกพรีเซ็ต

1. เปิด GConverter แล้วเลือก **ไฟล์ที่จะแปลง** ในเมนูด้านซ้าย
2. เลือก **พรีเซ็ตเริ่มต้น** ด้านล่างของตาราง เช่น `To Webp`
3. ตรวจชื่อพรีเซ็ตก่อนเพิ่มไฟล์ แอปจะเริ่มแปลงตามพรีเซ็ตที่เลือกทันทีหลังรับไฟล์

![หน้าคิว GConverter มีปุ่มเพิ่มไฟล์ด้านบนและพรีเซ็ตเริ่มต้นอยู่ใต้ตาราง](docs/images/gconverter/01-queue.jpg)

### 2. เพิ่มไฟล์

- **จากแอป** กด **เพิ่มไฟล์** เลือกไฟล์หนึ่งรายการหรือหลายรายการในหน้าต่าง Windows แล้วกด **เปิด**
- **ลากแล้ววาง** ลากไฟล์จาก File Explorer ลงในหน้าคิว แอปจะใช้พรีเซ็ตเริ่มต้นที่เลือกอยู่
- **จากเมนูคลิกขวา** คลิกขวาที่ไฟล์ใน Explorer แล้วเลือก **GConverter** จากนั้นเลือกหมวดและพรีเซ็ต เช่น **Images → To Webp** หากเมนูหลักไม่แสดง GConverter ให้เปิด **แสดงตัวเลือกเพิ่มเติม** ก่อน วิธีนี้ใช้พรีเซ็ตที่กดจากเมนูของ Explorer

### 3. ติดตามคิวและหาไฟล์ผลลัพธ์

1. ดูคอลัมน์ **สถานะ** และ **ความคืบหน้า** สถานะจะเปลี่ยนจากรอแปลงเป็นกำลังแปลง แล้วเป็น **เสร็จสิ้น** หรือ **ล้มเหลว**
2. กดลูกศรหน้าไฟล์เพื่อขยายแถว แล้วดูตำแหน่งต้นฉบับและผลลัพธ์ หากแปลงล้มเหลว ให้เริ่มจากรายละเอียดข้อผิดพลาดในแถวเดียวกัน
3. ใช้ตำแหน่งที่แสดงเปิดโฟลเดอร์ใน Explorer โฟลเดอร์ปลายทางขึ้นอยู่กับเทมเพลตชื่อไฟล์และการตั้งค่าจัดกลุ่มผลลัพธ์ (ถ้ามีในรุ่นที่ใช้) จึงอาจอยู่ในโฟลเดอร์ย่อยข้างต้นฉบับ
4. ระหว่างประมวลผล ใช้ปุ่มยกเลิกในแถวที่รองรับ หรือ **ยกเลิกทั้งหมด** สำหรับคิวที่ยังมีงานรอหรือกำลังทำ

![ไฟล์ sample-logo.webp แปลงด้วย To Webp สำเร็จที่ 100 เปอร์เซ็นต์](docs/images/gconverter/02-conversion-done.jpg)

### 4. ปรับพรีเซ็ต

1. เปิด **พรีเซ็ตและการตั้งค่า → พรีเซ็ตการแปลงไฟล์**
2. เลือกพรีเซ็ตในรายการด้านซ้าย หากต้องการเก็บค่าเดิมไว้ ให้ใช้ **ทำสำเนาพรีเซ็ต** ก่อนแก้ไข
3. ตรวจ **รูปแบบผลลัพธ์** และ **รูปแบบไฟล์นำเข้า** แล้วปรับตัวเลือกที่เกี่ยวข้อง เช่น คุณภาพ เสียง หรือความเร็วเข้ารหัส ตัวเลือกที่แสดงขึ้นอยู่กับชนิดไฟล์ปลายทาง
4. กด **บันทึก** แล้วกลับไปหน้าคิวเพื่อเลือกพรีเซ็ตที่ต้องการใช้

![หน้าแก้พรีเซ็ต To Webp แบบใหม่ แยกการตั้งค่าการเข้ารหัสและชนิดไฟล์นำเข้า](docs/images/gconverter/03-preset-editor-dark-th.png)

ภาพพรีวิวหน้าแก้พรีเซ็ตจากสาขา `dev` ในโหมดมืด ใช้รายการพรีเซ็ตตัวอย่าง

### 5. ตั้งภาษา จำนวนงานพร้อมกัน และเมนู Explorer

ที่ **พรีเซ็ตและการตั้งค่า → แอปพลิเคชัน** มีตัวเลือกภาษา จำนวนงานที่แปลงพร้อมกัน บางรุ่นมีตัวเลือกจัดกลุ่มไฟล์ผลลัพธ์ลงโฟลเดอร์ หากเครื่องใช้ทรัพยากรสูงระหว่างแปลง ให้ลองลดจำนวนงานพร้อมกันแล้ววัดกับไฟล์ชุดเดิม

ถ้าไม่พบเมนู GConverter ใน Explorer ให้เลื่อนลงไปที่ **เมนูคลิกขวาใน File Explorer** แล้วกด **เพิ่มหรืออัปเดตเมนู** จากนั้นปิดเมนูคลิกขวาเดิมแล้วเปิดใหม่

![แท็บแอปพลิเคชันแสดงภาษาไทย จำนวนงานแปลงพร้อมกัน และตัวเลือกจัดกลุ่มผลลัพธ์](docs/images/gconverter/04-application-settings.jpg)

### ขั้นตอนที่เกิดขึ้นเมื่อส่งไฟล์เข้าคิว

`รับไฟล์และพรีเซ็ต → ตรวจชนิดไฟล์ → กำหนดปลายทาง → แปลงและรายงานสถานะ → จัดการไฟล์หลังจบงาน`

- พรีเซ็ตและชนิดไฟล์ต้นทางใช้กำหนดเส้นทางการแปลง งานวิดีโอและเสียงมักใช้ FFmpeg ส่วนงานภาพและเอกสารมีเส้นทางเฉพาะตามฟอร์แมต
- แอปคำนวณชื่อและตำแหน่งผลลัพธ์ก่อนเริ่มแปลง เมื่อสำเร็จจึงทำตามตัวเลือกหลังแปลงของพรีเซ็ต เช่น เก็บ ย้าย หรือลบต้นฉบับ ตรวจตัวเลือกนี้ก่อนใช้กับชุดใหญ่
- หากหลายนามสกุลแปลงด้วยพรีเซ็ตเดียวกันไม่ได้ ให้แยกไฟล์ตามชนิด แล้วเพิ่มทีละกลุ่มด้วยพรีเซ็ตที่รองรับ

อ่านรายละเอียดเอนจินและฟอร์แมตได้ใน [สเปกการแปลงไฟล์](documentation/specifications/01_COMPRESSION_ENGINE.md)

## Acknowledgements

GConverter is a port of **File Converter** — Copyright © 2014 Adrien Allard
([Tichau/FileConverter](https://github.com/Tichau/FileConverter)), licensed under GPL-3.0.
The conversion semantics (output formats, encoder mappings, the preset concept, the XML
settings schema) originate from that project. This port was built by studying that source
under the terms of GPL-3.0, and it is distributed under GPL-3.0-or-later in return.
Big thanks to Adrien Allard and the File Converter contributors for a decade of great,
genuinely useful open-source software.

## How this project was built (AI agents, in plain English)

This repository was developed almost entirely by **AI coding agents** coordinated by a
planner session — here is exactly how, because we think the process is as interesting as
the product.

### Stage 1 — three analysts read the original C# code in parallel

Three AI agents were dispatched at the same time, each writing one deep specification
document extracted line-by-line from the legacy source (every formula, table, flag and
edge case, cited with `file:line`):

| Agent | What it dissected | Output |
|---|---|---|
| **Engine analyst** | every conversion pipeline: ffmpeg argument templates, bitrate/quality math (37 exact breakpoints), ImageMagick-era image rules, ICO/GIF/Office/CD-audio chains, job lifecycle & file-safety rules | `documentation/specifications/01_COMPRESSION_ENGINE.md` |
| **Data analyst** | the XML settings format (v4 + migrations v1–v4), **all 76 default presets** cataloged row-by-row, the 24-token output-filename template engine, path validation/uniqueness rules | `documentation/specifications/02_PRESETS_AND_FILES.md` |
| **System analyst** | the Windows shell-extension protocol, CLI flags + exit codes, single-instance problems with 500-file selections, queue concurrency, every window/MVVM behavior, 154 UI strings + 29 locale files | `documentation/specifications/03_QUEUE_AND_SYSTEM_CONTRACT.md` |

### Stage 2 — a hostile auditor double-checked everything

A fourth agent re-verified the three specs **against the real C# source**, machine-counted
every table (presets, extensions, error codes, locales), and fixed 22 caught defects —
then condensed all three specs into one frozen blueprint
(`documentation/specifications/00_MASTER_BLUEPRINT_GO_WAILS.md`: shared types, 27 bound methods, event schemas,
concurrency design) so the builders could work in parallel without drifting apart.

### Stage 3 — four builders, non-overlapping turf

A foundation pass locked the shared types first; then four agents built simultaneously,
each owning directories no other agent may touch:

| Agent | Built |
|---|---|
| **Config builder** | settings XML engine with v1–v4 migration + golden-file tests, template engine, diagnostics logger |
| **Engine builder** | all conversion pipelines (ffmpeg process supervisor with Job Objects, pure-Go image pipeline, hand-rolled ICO/IDispatch-COM/CD-audio), job queue, clipboard |
| **Shell builder** | Wails host + all 27 bound methods, named-pipe single-instance coalescer, context-menu registry installer, CLI parser with legacy exit codes, 28 locale catalogs |
| **UI builder** | React + strict-TypeScript app: virtualized 500-row queue at 60 fps, preset studio, settings, diagnostics — zero `any`, zero stubs |

### Stage 4 — QA that runs the real thing

* **~250 Go tests** across 13 packages, re-run repeatedly (`-count=3`) plus a race-detector
  sweep with a portable C toolchain (4 real data races were found this way and fixed at
  root cause — see `documentation/reports/QA_RELEASE_REPORT.md` addendum).
* **550-file stress test** with Thai Unicode filenames, spaces and parentheses: 550/550
  outputs, every file decoded and its original UTC timestamp verified.
* **Live Windows tests**: named-pipe burst from 25 simulated Explorer launches → collapses
  to a single window; context-menu register → convert → unregister round-trip with proof
  that unrelated registry keys are untouched.
* Anti-cheat rules on the agents themselves: no `TODO`s, no stub converters, no mocks in
  shipped code, and every count in every doc machine-verified.

### Techniques worth stealing

Phase-gated swarm prompts · verbatim extraction with source citations · hostile-audit pass
before any code · a frozen contract document as the single source of truth · strictly
non-overlapping write scopes for parallel agents · per-agent checkpoint logs so a crash
never loses work · machine-counted numbers everywhere · real-binary QA instead of
"trust me bro".

The orchestrator + every agent ran on **Qwen3.8-Flash** via the **Charmbracelet Crush CLI**
(~14 agent sessions, ~1,700 tool calls). The **exact prompts** used to dispatch every
stage are archived verbatim in [agent prompts](documentation/prompts/agent/) — and the
methodology they implement comes from the user-authored phase briefs in [methodology briefs](documentation/prompts/methodology/).
Full toolchain/version tables: [`documentation/development/BUILD_PROCESS.md`](documentation/development/BUILD_PROCESS.md).

## Repository sitemap

| Path | Role |
|---|---|
| `main.go`, `app*.go` | Wails host, bound methods (27 + middleware + updater), 9 events, headless CLI dispatch |
| `internal/domain/` | frozen contracts: types, enums, DTOs, interfaces — the single source of truth |
| `internal/config/` | Settings XML v4 load/save, v1→v4 migrations, preset CRUD, registry access |
| `internal/pathutil/` | output-filename template engine (24 tokens), unique paths, validation |
| `internal/diagnostics/` | ring-buffer logger, `Diagnostics.log`, event sink seam |
| `internal/converter/` | ffmpeg / image / ICO / GIF / Office / CD-audio / Ghostscript pipelines |
| `internal/engine/` | job lifecycle state machine, bounded pool, 80 ms batched progress, cancel |
| `internal/clipboard/` | CF_HDROP Windows clipboard writer |
| `internal/ipc/` | CLI parser, named-pipe single instance, 150 ms batch coalescer |
| `internal/shell/` | context-menu registry installer (Windows 10 + 11 shapes, safe uninstall) |
| `internal/mwmanager/` | middleware status + user-confirmed on-demand Ghostscript installer |
| `internal/updater/` | GitHub Releases feed probe + self-update (download, verify, swap, cleanup) |
| `cmd/shell-launcher/` | tiny GUI-subsystem helper invoked by Explorer verbs |
| `frontend/` | React + TypeScript UI (virtualized queue, preset studio, 28 locales) |
| `assets/` | embedded `Settings.default.xml` + `i18n/*.json` locale catalogs |
| `build/bin/`, `build/middleware/` | release artifacts (exes, staged middleware zips) |
| `documentation/` | guides, specifications, reports, development history, prompts and licensing |
| `docs/images/` | screenshots used by the README and user guide |
| `docs/UPDATE_FLOW.md` | self-update contract: feed, asset naming, swap mechanics, failure modes |
| `tests/stress/` | 550-file integration suites |

## Windows installer

Open `GConverter-Setup-x64.exe`, choose whether to add the File Explorer context menu,
and click **Install**. Setup installs GConverter for your Windows user, adds a Start
menu shortcut, and installs WebView2 if needed. FFmpeg is included. Windows **Installed
apps** can uninstall GConverter. Updates preserve your presets and preferences.

To build the installer from this repository, install NSIS and run
`.\scripts\build-installer.ps1 -FFmpegDirectory <folder>` in PowerShell. The FFmpeg
folder must contain `ffmpeg.exe` and `ffmpeg-LICENSE.txt`. The installer is written to
`build/bin/GConverter-Setup-x64.exe`.

For a release smoke test, close running GConverter windows and run
`pwsh -File scripts/test-installed-conversion.ps1`. It copies the installer payload
to a temporary, write-protected program directory, sends a PNG with a Thai filename
through the Explorer launcher, and verifies the WebP and FFmpeg process cleanup.
Use `-ProgramDirectory <folder>` to test a different installed bundle.

## Quick start (portable)

1. Build or download `gconverter.exe` + `gconverter-launcher.exe` into one folder.
   Release zips ship `ffmpeg.exe` next to the exe (bundled, GPL-3.0).
2. PDF presets need Ghostscript (AGPL-3.0): GConverter offers a one-click, user-confirmed
   on-demand install into your user folder (no admin rights); or place `gswin64c.exe` +
   `gsdll64.dll` next to the exe / on PATH yourself (`documentation/development/MIDDLEWARE_PLAN.md`).
3. Run `gconverter.exe --register-shell-extension <path>` — or open
   `gconverter.exe --settings` and press **Register context menu**.
4. Right-click files → **GConverter** → pick a preset. Done.

### Output organization

By default every conversion run collects its outputs into a folder named
`GConverter - <OutputType> - <yyyy-MM-dd HH-mm>` (e.g. `GConverter - Webp - 2026-11-29 04-31`)
created **next to each source file's directory** — one right-click invocation is one run, so
files from several folders each get their own group folder, while every output of the run
(including multi-page PDF pages and ICO frame sets) shares it. The run timestamp is captured
once per invocation, never per file. Turn it off with **Settings → Application →
"Group outputs into a folder per conversion"** to get the classic layout (outputs next to the
inputs).

**Skip rule (power-user templates win):** a preset is only wrapped when its output file name
template keeps the output beside the input. Presets whose template contains a folder-producing
token — `(path)`/`(p)` with extra path text, `(d0…dN)` ancestors, or the `(p:d)`/`(p:music)`/
`(p:v)`/`(p:pictures)` special-folder family (like the shipped "DVD Extraction" presets) — or
that otherwise render to a different directory, write exactly where the template says.
Filename-only customizations (`(p)(f)-small`, `(p)(f) (720p)`, the `(n:i) of (n:c)` page
counter) still group. Harnesses can force the behavior with `GCONVERTER_GROUP_OUTPUTS=0|1`.

## Updating GConverter

Two honest paths (full contract: `docs/UPDATE_FLOW.md`). The feed is **our** GitHub Releases —
`https://api.github.com/repos/apkgap/GConverter/releases/latest` — not the legacy upstream
manifest, so updates only appear once a release is published here.

**In-app auto-update (default).** Open **Upgrade** in GConverter:

1. **Check for updates** — compares the latest release tag (`vX.Y.Z`) with the running version
   (one-day check cache, like the original app; offline or "no release published yet" is shown
   as such, never as an error dialog).
2. **Download update (≈43 MB)** — after you acknowledge the size and whether the release ships a
   `checksums.txt` (when present, the archive's SHA-256 is verified before anything is staged;
   when absent the app says so explicitly). The archive lands in
   `%LOCALAPPDATA%\GConverter\update`; a live progress bar and **Cancel download** are provided.
3. **Restart and update to X.Y.Z** — GConverter renames its own running binary aside, installs
   the verified files over the application folder, launches the new `gconverter.exe` and exits.
   No admin rights are ever requested; settings and user data are never touched; the Windows
   context menu keeps working because the exe path does not change. If the folder is busy, the
   update stays staged and finishes automatically at the next start. If the folder is not
   writable (e.g. Program Files), the app hands off to the release page instead.

**Manual update (always available).** Press **Open release page** (or the same link when the
in-app folder is locked), download `GConverter-<ver>-win64.zip`, and extract it over the
application folder — the portable layout means one folder, nothing else.

**Release-asset convention** (maintainers — every future tag): attach
**`GConverter-<ver>-win64.zip`** (the portable folder zipped under a single
`GConverter-<ver>-win64/` root) **plus `checksums.txt`** (sha256 line for that zip). Tags are
`v<MAJOR>.<MINOR>.<PATCH>`; bump the embedded version (`internal/ipc/cli.go`, `wails.json`,
`build/windows/info.json`) in the same release commit so updated installs stop advertising
themselves as outdated.

## Building from source

```
cd frontend && npm install && npm run build && cd ..
CGO_ENABLED=0 go build -tags production -trimpath -buildvcs=false -ldflags "-s -w -H windowsgui" -o build/bin/gconverter.exe .
CGO_ENABLED=0 go build -tags production -trimpath -buildvcs=false -ldflags "-s -w -H windowsgui" -o build/bin/gconverter-launcher.exe ./cmd/shell-launcher
```

Requires Go 1.22+ and Node 18+. Tests: `go test ./...` (add `-race` where a C toolchain
exists — e.g. portable w64devkit, per-command `CGO_ENABLED=1` only). The `production`
build tag is **mandatory**: without it Wails links a dev stub.

## License

Copyright (C) 2026 GConverter contributors (maintainer: [apkgap](https://github.com/apkgap)).
Copyright (C) 2014-2024 Adrien Allard — the original File Converter this work is a
GPL-3.0-based port of.

This program is free software: you can redistribute it and/or modify it under the terms
of the GNU General Public License as published by the Free Software Foundation, either
version 3 of the License, or (at your option) any later version. See `documentation/licensing/LICENSE.md`.
