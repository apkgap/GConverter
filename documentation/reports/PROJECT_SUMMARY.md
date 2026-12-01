# สรุปโปรเจกต์ GConverter (Project Summary)

> สรุปทั้งรอบเดียวจบ — อ่านแทนการไล่ไฟล์อื่นทั้งหมด
> chi้แหล่งอ้างอิงท้ายแต่ละหัวข้อถ้าต้องการรายละเอียดเชิงลึก

## 1. มันคืออะไร

**GConverter** คือพอร์ตเต็มรูปแบบของ [File Converter 2.2.0](https://github.com/Tichau/FileConverter)
(C#/.NET/WPF, GPL-3.0) มาเป็น **Go + Wails v2 + React/TypeScript** สำหรับ Windows 10/11 x64
— แปลงไฟล์จากคลิกขวา: 17 output types, 76 presets, คิว 500+ ไฟล์, 28 ภาษา (มีไทย)

## 2. กระบวนการสร้าง (AI agent swarm)

สายพาน 4 เฟสตาม playbook ใน `documentation/prompts/methodology/` — agent ~20 ตัว,
~2,500 tool calls, โมเดล Qwen3.8-Flash บน Crush CLI (รายละเอียด: `documentation/development/BUILD_PROCESS.md`,
prompt จริงทุกฉบับ: `documentation/prompts/agent/`)

| เฟส | ผลลัพธ์ |
|---|---|
| 1 — reverse-engineer | สเปค 3 เล่มถอดจาก C# แบบ line-by-line (`documentation/specifications/01–03`) |
| 1.5 — hostile audit | พบ+แก้ 22 defects, ล็อก contract (`00_MASTER_BLUEPRINT`), ledger: `reports/AUDIT_REPORT.md` |
| 2 — build swarm | 4 workers ขนาน scope ไม่ทับกัน: config/pathutil · converter/engine/clipboard · shell/ipc/app/i18n · React UI |
| 3 — QA | gates G1–G7 + stress 550 ไฟล์ชื่อไทย: `reports/QA_RELEASE_REPORT.md` |
| hardening | race sweep (แก้ 4 data races), rebrand, registry separation, batch-fan perf, skeleton UI |

## 3. จุดที่เหนือกว่าของเดิม (พิสูจน์แล้ว)

- 500+ ไฟล์ = หน้าต่างเดียว คิวเดียว ศูนย์ชื่อชน (ของเดิมแตกหลาย process)
- cancel/crash → ลูกทุกตัวตายใน ~0.5s ไม่มี partial file ค้าง (Job Objects)
- ติดตั้งคลิกขวาไม่ต้อง admin, ถอนไม่แตะคีย์คนอื่น
- **เร็วกว่า 1.67–5.1× บน WebP batch** หลังทำ batch-fan (A/B จริง: `reports/PERF_AB_REPORT.md`)
- แก้บั๊ก upstream 8 จุด + เทสต์ 250 ตัว + race-proven (ของเดิมไม่มีเทสต์เลย)
- ขนาด 13MB portable vs installer ~130MB

จุดที่ของเดิมยังดีกว่า: แปลงรูปไฟล์เดี่ยว ๆ, ฟอร์แมต xcf/RAW/heic/svg (declared gap), RAM ขณะ UI เปิด
— ดูตารางเต็ม: `reports/COMPARISON_1PAGE.md` / `reports/COMPARISON_VS_LEGACY.md`

## 4. ฟีเจอร์เด่นเฉพาะตัว

- **Run folder**: ผลแปลงรวมใน `GConverter - <type> - <วันเวลา>\` ต่อครั้งกด (default เปิด, toggle ใน Settings)
- **เมนูครบ 76 presets** + ทรงใหม่รองรับ Windows 11 menu, ทางเข้า Settings ผ่าน Configure presets
- **Progress ไหลจริง** ทั้งโหมดไฟล์เดียวและ batch (12.5Hz)
- **Auto-update จาก repo ตัวเอง**: Check → Download (sha256) → swap exe ตอนรัน + relaunch → cleanup อัตโนมัติ
  (กลไกเต็ม: `docs/UPDATE_FLOW.md`)
- **Middleware**: ffmpeg bundle ใน zip / Ghostscript โหลด when-needed (นโยบาย license: `licensing/THIRD_PARTY.md`)
- **Skeleton loading** ทุกจุดที่รอข้อมูลจาก Go

## 5. ลิขสิทธิ์ — สรุปที่คุยกัน

เป็น derivative ของ GPL-3.0 → **แจกฟรีได้ ต้องเปิดซอร์สใต้ GPL ต่อ** (ตัดโค้ดให้ "ไม่ติด" ทำไม่ได้;
ทางปิดซอร์สมีแค่ clean-room รอบสอง หรือ commercial license จากผู้เขียนเดิม — วิเคราะห์เต็ม:
`licensing/GPL_CLEANROOM_ROADMAP.md`) สถานะปัจจุบัน: เปิดใต้ GPL-3.0 พร้อม credit Tichau ใน README

## 6. สถานะปัจจุบัน (2026-11-29)

```
GitHub:  apkgap/GConverter   main = dev = HEAD, tag v2.2.2 ตรงกัน
Local:   build/bin/gconverter.exe (13.9MB) + gconverter-launcher.exe — build จาก tree ที่ tag
Release: GConverter-2.2.2-win64.zip (40MB) + checksums.txt พร้อม publish (เหลือ 3 คลิกในเบราว์เซอร์)
เครื่องผู้ใช้: เมนูคลิกขวาลงทะเบียนแล้ว, Settings.user.xml ของเดิมเข้ากันได้
```

## 7. สิ่งที่ยังค้าง (honest list)

- [ ] Publish GitHub release v2.2.2 (manual — ต้อง login)
- [ ] Manual acceptance: Explorer จริง 500+ ไฟล์, UI ไทย, Office chain, CD rip (ไม่มีไดรฟ์ทดสอบ)
- [ ] `-race` บน CI (เครื่องนี้ใช้ gcc portable ชั่วคราว)
- [ ] ทางเลือก `magick.exe` engine คืน xcf/RAW/heic (interface เว้นช่องไว้แล้ว)
- [ ] RAM tuning: batch pool สูง peak ใหญ่ (แนะนำ pool ≤ 14 หรือ chunk ≤ 12)
