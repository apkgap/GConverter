# How This Project Was Built — Full Process Transparency

> GConverter v2.2-parity port ถูกสร้างด้วย **AI agent swarm** เกือบ 100% — เอกสารนี้บันทึก
> เครื่องมือ โมเดล เทคนิค และลำดับขั้นตอนทั้งหมด เพื่อให้ใครก็ตาม reproduce กระบวนการนี้ได้
> (prompt จริงทุกฉบับเก็บแยกไว้ที่ [`prompts/`](../../docs/prompts/README.md))

## 1. Runtime & Toolchain

**ตัวแอป (ผลลัพธ์)**
- Windows 10/11 x64, ไม่มี installer dependency อื่นนอกจาก **WebView2 Runtime** (มากับ Win11)
- ทำงาน portable: `gconverter.exe` + `gconverter-launcher.exe`
- Media engines เป็น external process: ffmpeg (detect ข้าง exe / env / PATH), Ghostscript (โหลด on-demand ผ่าน mwmanager)
- Build ไม่มี CGO (`CGO_ENABLED=0`) — cross-compile ได้, ไม่ต้องการ C toolchain

**Build & Dev เครื่องมือจริงที่ใช้**

| Tool | เวอร์ชัน | ใช้ทำอะไร |
|---|---|---|
| Go | 1.27.4 | compile/test ทั้ง backend (module `github.com/apkgap/gconverter`, go directive 1.22) |
| Node / npm | 24.16 / 11.13 | frontend build |
| Wails | v2.10.2 (library เท่านั้น — CLI ไม่ได้ใช้ เพราะ `go install` ถูกระงับ; ใช้ manual build: `npm run build` → `//go:embed` → `go build -tags production -ldflags "-s -w -H windowsgui"`) | desktop framework |
| TypeScript | 5.6 strict (`no any`, zero ts-ignore) | UI types |
| Python | 3.14 | scripts ตรวจสอบ count/round-trip, registry ops, SHA-256, resx→JSON extraction |
| w64devkit gcc | 16.2.0 (portable, per-command เท่านั้น) | รัน `go test -race` — ไม่ต่อเข้า system PATH เพื่อรักษา CGO_ENABLED=0 invariant |
| git | 2.54 | repos: legacy fork (read-only) + repo นี้ |
| ffmpeg / Ghostscript | 8.0.1-essentials / 10.02.1 | เป็น **test fixtures จริง** (smoke/stress) จาก tree ของ legacy |

**AI Runtime (ฝั่งสร้างโปรเจกต์)**

| Component | What |
|---|---|
| Orchestrator + ทุก subagent model | **Qwen3.8-Flash** (provider: qwen-code) — ทุก agent สืบทอด session model ไม่มี override |
| Agent CLI | **Charmbracelet Crush CLI** (`agent_dispatch` / `agent_send` / `agent_status` + tools: view, write, edit, multiedit, grep, glob, bash [mvdan/sh], job control) |
| Shell จริงบนเครื่อง | mvdan/sh (ไม่มี grep/sed/head/wc —บังคับใช้ file tools, ซึ่งเป็นส่วนหนึ่งของ protocol) |
| จำนวน agents / volume | 14 agent sessions, ~1,700+ tool calls, ~10 ชั่วโมง |
| อีก session ขนาน | มี AI session ใน IDE อื่นของผู้ใช้ร่วมแก้ (modernize เมนูเป็น numbered MUIVerb shape สำหรับ Windows 11 new-context-menu, 16-item cap) — ถูก reconcile เข้า contract ในภายหลัง (ดู BUILDLOG_SHELL.md) |

## 2. Methodology — เทคนิคที่ใช้ (และทำไม)

1. **Phase-gated pipeline** ตาม `prompts/01–04` (user-authored):
   `Phase 1 reverse-engineer → 1.5 hostile audit + blueprint lock → 2 build swarm (Stage 0 foundation ก่อน แล้ว Worker A–D ขนาน) → 3 QA gates`
2. **White-box reverse engineering**: agent อ่าน C# ทีละไฟล์ แล้วถอดสูตร/ตาราง/CLI templates แบบ
   verbatim พร้อม `file:line` — เป้าคือ "คนเขียน Go ไม่ต้องเปิด C# อีก"
3. **Anti-slop mandate**: ห้าม TODO/`...`/etc./coverage แบบตัวอย่าง — สแกน forbidden-token
   เป็น gate ทุกเฟส; ตารางต้องครบจำนวนจริง (preset 76 = 76 แถว, ตรวจด้วยเครื่อง)
4. **Non-overlapping write scopes**: แต่ละ agent ถือ directory ของตัวเอง + checkpoint file
   (`BUILDLOG_X.md`) — 4 workers ขนานโดยไม่ชนกัน, crash-safe resume ผ่าน `documentation/history/PROGRESS.md`
5. **Machine-verified counts**: ทุกตัวเลข (76 presets, 62 extensions, 154 keys, 10 error codes,
   28 locales) compute จาก source จริงสองทาง แล้ว cross-check กัน
6. **Contract-first parallel build**: `docs/00_MASTER_BLUEPRINT` ล็อก domain types + 27 bound
   methods + event schemas ก่อน fan-out → workers compile ร่วมกันได้ first try
7. **Real-artifact QA**: ไม่ใช่แค่ unit — exe จริง, pipe จริง, HKCU registry จริง (isolated test
   roots + no-pollution asserts), stress 550 ไฟล์ชื่อไทย/spaces/parens, ตรวจ decode+timestamp
   รายไฟล์, PE SUBSYSTEM header, SHA-256 ทุก artifact
8. **Race sweep**: พอ gcc portable พร้อม → `go test -race -count=3` เจอ 4 concurrency bugs จริง
   (แก้ root-cause, ห้ามลดเกรดเทสต์) → release เป็น race-proven
9. **Post-release hardening**: rebrand GConverter + legacy-registry separation + shell
   reconciliation + middleware distribution plan (ffmpeg bundled / gs on-demand)

## 3. Timeline สรุป (session 2026-11-28 → 11-29)

| # | Stage | Agent | Output หลัก |
|---|---|---|---|
| 1 | workspace analysis | orchestrator | root `documentation/development/AGENTS.md` |
| 2 | Phase 1 specs ×3 ขนาน | doc1/doc2/doc3 | `docs/01–03` (2,751 บรรทัด) |
| 3 | Phase 1.5 audit | auditor | `docs/00` blueprint 2,254 บรรทัด + `AUDIT_REPORT.md` (22 defects แก้) |
| 4 | Stage 0 foundation | coordinator | go.mod, `internal/domain`, scaffold, gates เขียว |
| 5 | Phase 2 workers ×4 ขนาน | A/B/C/D | config/pathutil/diagnostics · converter/engine/clipboard · app/ipc/shell/launcher/i18n · React UI |
| 6 | Phase 3 QA G1–G7 | qa | exes ตัวแรก + `QA_RELEASE_REPORT.md` + เจอ/แก้ stub-build defect |
| 7 | race hardening | go concurrency | `-race -count=3` green + 4 bugs |
| 8 | rebrand | rebrand | GConverter + registry separation + legacy Path repair |
| 9 | shell reconcile | shell | MUIVerb shape + root-command hotfix ใน source |
| 10 | middleware plan | mw | `internal/mwmanager` + `documentation/development/MIDDLEWARE_PLAN.md` |

## 4. อ่านต่อ

- Prompt จริงทุกฉบับ: [`docs/prompts/`](../../docs/prompts/README.md) + ต้นฉบับ methodology: [`../prompts/`](../../prompts/)
- เหตุผลทาง license: [LICENSE.md](../licensing/LICENSE.md), [THIRD_PARTY.md](../licensing/THIRD_PARTY.md), [GPL_CLEANROOM_ROADMAP.md](../licensing/GPL_CLEANROOM_ROADMAP.md)
- Resume playbook: [../PROGRESS.md](../history/PROGRESS.md)
