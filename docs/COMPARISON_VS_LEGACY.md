# เปรียบเทียบ Go Port vs ของเดิม (File Converter 2.2.0 C#)

> อ้างอิงจากสเปคที่ audit เทียบ source ทีละบรรทัด (`docs/00`–`03`, `AUDIT_REPORT.md`) และผล build/test ของ Workers A–D
> สถานะ: ตัวเลข performance จริงรอผลวัดจาก Phase 3 (QA stress G1–G7) — รายการที่ "รอวัด" ระบุไว้ชัดเจน

## ✅ ดีกว่าของเดิม

### โครงสร้าง/พฤติกรรมระบบ
1. **เลือก 500+ ไฟล์คลิกขวา** — ของเดิม: Explorer แตก invocation เป็นหลาย process (ปัญหา command line 8,000 ตัวอักษร) → หลายหน้าต่างแย่งคิวกัน, สุ่ม preset ผิด (บั๊ก issue #614 ใน CHANGELOG ของเดิม)
   → ของเรา: single-instance + named pipe `\\.\pipe\GConverterIPC` + 150ms batch coalescer = หน้าต่างเดียว คิวเดียว รวมทุก invocation เข้า job เดียว
2. **Process hygiene เวลา cancel/crash** — ของเดิมมี intermediate รั่ว (palette PNG, ไฟล์ chaining ของ GIF/Office) และ child ffmpeg อาจค้าง
   → ของเรา: Windows Job Object `KILL_ON_JOB_CLOSE` — process ลูกตายหมดเมื่อ parent ล่ม/ถูก kill + cleanup partial output ทุกเส้นทาง fail/cancel (Worker B test 1600×1600 AVIF ถูกฆ่าที่ 300ms → ไม่มี orphan, ไม่มี partial file)
3. **ไม่ต้องใช้ admin ในการติดตั้ง context menu** — ของเดิม: COM DLL + strong-name key + SharpShell RegAsm + ต้อง elevated; DLL ถูกล็อกโดย Explorer ตอน unregister
   → ของเรา: registry verbs ล้วน (HKCU per-user ได้เลย, HKLM เฉพาะเมื่อ elevated) + ผู้ปกป้อง path `assertManagedPath` ลบเฉพาะคีย์ของตัวเอง (live-verify แล้วว่าไม่แตะ class อื่น เช่น handler ของ `.png`)
4. **Startup เร็วกว่า** — native Go exe ไม่ต้องโหลด .NET Framework 4.8 + WPF assemblies (CLI flags เช่น `--version` ทำงาน headless เร็ว ไม่ต้องเริ่ม GUI)
5. **Dependencies น้อยลง** — ของเดิมต้องการ .NET Framework 4.8, SharpShell, Magick.NET native assemblies, NetOffice interop, Ripper/yeti DLLs
   → ของเรา: exe เดียว (ffmpeg/ghostscript เป็น external ที่ resolve ได้หลายทาง: ข้าง exe → dev path → env → PATH)
6. **UI ไม่หน่วงแม้คิวยาว** — virtualized list 500–5,000 คิว @60fps + batched event 80ms (≈12.5Hz) แทนการ update ต่อ-event ของเดิมที่ flood เมื่อ 500 job
7. **CLI flags พัง ๆ ไม่ exit ผิด** — ของเดิม: flag ที่ขาด value ทำ `break` เงียบ ๆ; unknown flag คืนแบบไม่ตั้ง error code
   → ของเรา: exit code ตาม error model ครบ (`--bogus-flag` → 0x10 ทดสอบจริงแล้ว)

### บั๊กของเดิมที่ fix แล้วใน port นี้ (ทุกข้อ verify จาก C# source)
| บั๊กเดิม | หลักฐาน | port แก้ |
|---|---|---|
| Excel→PDF นับหน้าเฉพาะ **ชีตสุดท้าย** (PDF หลายชีตเหลือ 1 หน้า) | `ConversionJob_Excel.cs` | นับ SUM ทุกชีต |
| เลือก OutputType **Avif** ใน settings แล้ว preset พัง (ComboBox ไม่มี Avif → convertBack เป็น None) | `OutputTypeEnumToViewModel.ConvertBack` | Avif อยู่ใน selector + ครบ control matrix |
| Job ที่ enqueue ระหว่าง queue กำลัง prepare → **ไม่ถูกแปลงเลย เงียบ ๆ** | `ConversionService.cs:67-71` | lifecycle ใหม่รับ job เข้าคิวได้เสมอ |
| Upgrade แบบ install-on-exit **ตายทั้ง chain** (null-out `UpgradeVersionDescription` + NRE race) | `UpgradeService.cs:244` vs `Application.xaml.cs:132,143` | ไม่ port chain ที่ตาย — ใช้ probe + URL hand-off ที่ใช้งานได้จริง |
| ไฟล์ `FileConverter.ur.resx` ชื่อผิด culture → ภาษา Urdu ใช้ไม่ได้ | `Properties/` | ผลิต `ur.json` ครบ 154 คีย์ |
| `DisplayPresetIcons` ไม่มีใครเขียนค่าได้เลย (อ่านอย่างเดียว, เปิดไม่ได้จาก UI) | grep ทั้งรีโป: 6 read sites, 0 writers | เพิ่ม writer ลง HKCU + toggle ใน Settings |
| console window แวบตอน spawn tool เสริม (CreateNoWindow มี แต่บางเส้นทางพลาด) | various | CREATE_NO_WINDOW ทุกรอบ + exe ทุกตัวเป็น GUI subsystem |
| preset "Extract DVD" cda→วิดีโอถูก reject เงียบ ๆ (Audio≠Video ใน compat matrix) | `Helpers.IsOutputTypeCompatibleWithCategory` | พฤติกรรมคง parity แต่ diagnostics ชัดขึ้น (ไม่ fail แบบปริศนา) |

### ฟีเจอร์ที่ได้เพิ่ม
- ภาษาไทย **th.json 154 คีย์** (ของเดิมไม่มี Thai) + รวมเป็น 28 locales
- Copy All / Export Log ในหน้า Diagnostics (ของเดิมไม่มี) + สรุปจำนวนงาน/throughput/progress รวมบน header
- ระบบ preset folder/icon ทำงานได้จริงโดยไม่ต้อง reinstall (ของเดิมบาง scenario ต้อง refresh shell)

## ⚠️ แย่กว่า / สูญเสียความสามารถของเดิม

1. **Input formats หายบางชนิด (declared gap ตาม docs/00 §7)** — ของเดิมรับผ่าน Magick.NET native ที่มีในตัว:
   - `xcf` (GIMP), RAW (`cr2`, `dng`, ฯลฯ), `heic`, `svg` เข้าไม่ได้แล้วใน pipeline image-only
     → เครื่องจักร ffmpeg ชุดเดียวกับที่ bundled (8.0.1-essentials) ตรวจแล้ว**ไม่มี** decoder ของพวกนี้; จะคืนความสามารถต้องเพิ่ม ImageMagick portable (`magick.exe`) เป็น optional engine ภายหลัง (ออกแบบ interface รองรับไว้แล้วใน domain `Converter`)
2. **ความเร็วแปลงรูปภาพนิ่งล้วน ๆ อาจแพ้** — Magick.NET เป็น native C bindings ต่อ codec ตรง; ของเรา pure-Go (PNG/JPEG) + ffmpeg (WebP/AVIF) — ผ่าน/ไม่ผ่านเท่ากันต้องรอตัวเลข G4
3. **RAM รวมของ UI หนักกว่า** — WebView2 กิน ~100MB+ ของตัวเอง (WPF เบากว่าในแง่นี้); ตัวแอปเบาลงแต่ +webview แล้วอาจเสมอหรือมากกว่าในเครื่อง RAM ต่ำ *(ตรงกับที่คุณกังวลเรื่องการ์ดจอ/เครื่อง — เครื่องสเปคต่ำอาจรู้สึกชัดกว่า)*
4. **ต้องการ WebView2 Runtime** — Windows 11 มีในตัว, Windows 10 เก่าอาจต้องโหลดเพิ่ม (ของเดิมมีแค่ .NET Framework ที่มักมีอยู่แล้ว)
5. **Office conversion ยังพึ่ง MS Office จริงผ่าน COM** เท่าของเดิม (ไม่ worse แต่ไม่ improved) และ CDA rip เป็น IOCTL ใหม่ — ยังไม่ผ่านเครื่องที่มี CD จริง (manual acceptance)

## ❓ รอผลการวัดจาก Phase 3 (QA `cleo`)
- throughput + peak RAM 550 ไฟล์ (G4) เทียบกับ expectation ของเดิม (A/B ตรง ๆ ทำไม่ได้เพราะไม่ได้ build C# บนเครื่องนี้)
- ความเสถียร concurrency เมื่อไม่มี `-race` (gcc ติดตั้งไม่ได้/CGO ปิดตามกฎโปรเจกต์) — ใช้อาการ GOMAXPROCS + repeat ×3 แทน
- right-click 500+ ไฟล์จาก Explorer จริง (G6 manual checklist)

**สรุปสั้น**: side orchestration (คิว, process, cancel, startup, 500+ files, ไม่ต้อง admin) ชนะขาด
side codec ภาพนิ่งล้วน (xcf/RAW/heic/svg + ความเร็ว encode) ของเดิมยังกิน ours — ระบุไว้ตรง ๆ
ใน `docs/00` §7 แล้วว่า gap เหล่านี้ deliberate และต่อ `magick.exe` กลับมาได้ภายหลังโดยไม่ต้อง redesign
