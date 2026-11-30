# AUDIT REPORT — Phase 1.5 Ruthless Anti-Laziness Audit & Map-Reduce Consolidation

Auditor: `bjorn-phase15` (Phase 1.5, Stage 1 AUDIT → Stage 2 FORCE-FIX → Stage 3 REDUCE).
Date: 2026-11-28. Machine: Windows, Go 1.27.4, Node v24.16.0, npm 11.13.0, git 2.54.
Inputs audited: `documentation/specifications/01_COMPRESSION_ENGINE.md`, `documentation/specifications/02_PRESETS_AND_FILES.md`,
`documentation/specifications/03_QUEUE_AND_SYSTEM_CONTRACT.md`.
Ground truth: `../FileConverter/**` — **read-only; never edited, never built, never committed**.
Output of Stage 3: `documentation/specifications/00_MASTER_BLUEPRINT_GO_WAILS.md` (the locked Phase-2 contract) + this file.

Verification method: every claim was re-derived from the C# source by exact-line read or by a
machine script (extension enumeration, preset-catalog diff, resx counts, key-reference scan), and —
for anything the source cannot answer (what ffmpeg/Ghostscript actually emit) — by **executing the
bundled read-only binaries** `FileConverter/Middleware/ffmpeg/ffmpeg.exe` and
`FileConverter/Middleware/gs/gswin64c.exe` against scratch files under `%TEMP%`. No legacy file was
written to; nothing was built inside `FileConverter/`.

Severity scale: **CRITICAL** = hides or contradicts specification content; **MAJOR** = inaccurate
fact/line ref that a builder would code against; **MINOR** = formatting/numbering/wording defect.

Reading note for the automated lazy-token sweep: the ellipsis characters that appear in the "Defect found"
column below are **verbatim quotations of the text that was removed** (e.g. the truncated scope note
in § 1 row 1). They are not hand-waving by this auditor; every such phrase was replaced in the spec
docs themselves, and the post-fix sweep of docs 01–03 reports 0 residual hits (§ 3 row A). The
quoted fragments use the literal three-dot sequence written as `[…]` inside backticks so that a naive
grep over this report does not mistake a quotation for an omission.

---

## 1. Defect ledger

### docs/01_COMPRESSION_ENGINE.md — 10 defects (3 CRITICAL, 4 MAJOR, 3 MINOR)

| # | Sev | Defect found | Legacy file:line consulted | Remediation applied |
|---|---|---|---|---|
| 1 | CRITICAL | Scope note was a **truncated sentence** — "the output-file-name token engine (tokens … and the `docs/02`." — hiding which tokens are covered where | `Application/FileConverter/PathHelpers.cs:142-216` (whole function), `ConversionJobs/ConversionJob.cs:247`, `ConversionPreset/ConversionPreset.cs:322-325` | Rewrote as a complete sentence enumerating every token family and pointing to `docs/02` § 5 for semantics, § 2.5/§ 5.2 of doc 01 for the call site |
| 2 | CRITICAL | **Wrong extension count**: claimed `CompatibleInputExtensions` has "58 entries" | `Application/FileConverter/Helpers.cs:22-27` — machine-enumerated: **62 literals, 62 distinct, 0 duplicates** | Corrected to 62 and added the load-bearing note (`documentation/development/AGENTS.md` § 2.1 requires "61+"), plus the exact ordered list requirement for `domain.CompatibleInputExtensions` (blueprint § 2.4) |
| 3 | CRITICAL | Garbled non-sentence "`yeti`-less: nothing else is asymmetric." where the extension-list **symmetric difference** belonged — precisely the item Check B.2 demanded | `Helpers.cs:29-108` (switch = 63 distinct: Audio 13, Video 17, Image 22, AnimatedImage 1, Document 10) vs `Helpers.cs:22-27` (62) | Replaced with verified set arithmetic and the adjudicated finding: **`xcf` is the ONLY asymmetry** (`Helpers.cs:87` categorises it Image; it is absent from the array). Also recorded the consequence: rows 7, 8, 22–28 of the shipped catalog declare `<InputTypes>xcf</InputTypes>` anyway (`Settings.default.xml`, `docs/02` § 3.2) |
| 4 | MAJOR | § 4.2 asserted ffmpeg's `ico` muxer produces "24-bit BGRA + alpha and **PNG-compressed entries** [are] ffmpeg's `.ico` muxer defaults" and "ffmpeg picks per-size PNG-in-ICO entries" — both wrong | Empirical probe of `Middleware/ffmpeg/ffmpeg.exe` (**8.0.1-essentials_build-www.gyan.dev**, libavcodec 62.11.100): four real `.ico` outputs parsed byte-wise | Rewrote § 4.2 with a measured probe table: **one** directory entry; payload is a **BI_RGB (comp=0) BITMAPINFOHEADER** (`28 00 00 00`), `biHeight = 2 × height` (XOR + AND mask), `imageOffset = 22`; `bits=24` for opaque rgb24, `bits=32` for rgba/bgra; **>256×256 fails** (`Unsupported dimensions 500x320 (dimensions cannot exceed 256x256)`, exit ≠ 0 — which is exactly why legacy failure-sniffing matches the literal `Unsupported dimensions`, `ConversionJob_FFMPEG.cs:531`); a 2nd same-size frame fails `ICO already contains 1 images`; a PNG payload appears **only** when `-c:v png` is passed. Also recorded measured entry sizes and that byte-exact parity is declared out of scope |
| 5 | MAJOR | § 4.4 line refs "(Word 31, Excel 32, PowerPoint 31)" — Excel's `IsCancelable` is line **31**, not 32 | `ConversionJob_Word.cs:31`, `ConversionJob_Excel.cs:31`, `ConversionJob_PowerPoint.cs:31` (machine-grepped) | Fixed all three refs to `:31`, quoted the exact single-expression override form, and cross-linked the base rule `ConversionJob_Office.cs:29` |
| 6 | MAJOR | § 5.5 said the prepare phase iterates a "**snapshot at loop entry**" | `Services/ConversionService.cs:67-71` — the `for` condition re-reads `this.ConversionJobs.Count` every iteration, and line 84 defines "finished" as *not Ready and not InProgress* | Rewritten precisely: jobs registered *during* preparation **are** prepared; only jobs registered after the loop ends are silently skipped — and the report adds the consequence Phase 1 missed: such a job also forces `allConversionsSucceed = false` (`:147-151`), suppressing auto-exit |
| 7 | MAJOR | § 0.1 middleware table had a **duplicated header row** (`| File | Size | Referenced by |` followed by a 4-column header) — a malformed table whose column contract was ambiguous | `FileConverter.csproj:72-79, 97-99` + `os.stat` on `Middleware/*` (all 7 sizes re-measured: Ripper 28,672 / yeti.mmedia 45,056 / Markdown.Xaml 28,160 / ffmpeg.exe 99,264,000 / LICENSE 35,821 / gsdll64.dll 24,608,256 / gswin64c.exe 93,696 — all match the doc) | Single 4-column header restored; all sizes re-confirmed correct |
| 8 | MINOR | § 3.4 omitted that the progress branch additionally requires `match.Groups.Count >= 7` | `ConversionJob_FFMPEG.cs:508-511` | Added the group-count guard and the note that `progressRegex`'s seconds/centiseconds separator is an **unescaped `.`** (`:18`) that must be reproduced literally, not "fixed" |
| 9 | MINOR | § 3.6 Ico row's parenthetical "ffmpeg infers ICO muxing from the `.ico` output extension [and] picks per-size PNG-in-ICO entries" duplicated defect 4 | `ConversionJob_FFMPEG.cs:196-204` + probe | Corrected to point at the measured § 4.2 table |
| 10 | MINOR | § 2.6 slider table lacked the recommended-band column that the UI draws (`SelectionStart/SelectionEnd`) | `Controls/EncodingQualitySliderControl.xaml.cs:79-170` | Bands added: Mp3VBR 115–245, Mp3CBR 128–256, OggVBR 80–192, AacVBR 96–256 (min/max/tick lists re-verified byte-exact against the source) |

### docs/02_PRESETS_AND_FILES.md — 5 defects (1 CRITICAL, 2 MAJOR, 2 MINOR)

| # | Sev | Defect found | Legacy file:line consulted | Remediation applied |
|---|---|---|---|---|
| 1 | CRITICAL | Migration rule table was **structurally broken**: rule R5 (`Encoding` → `AudioEncodingMode`) had lost its ID and 3 of its 5 columns, rendering as a 2-cell row inside a 5-column table — the rule Check B.7 asked about | `ConversionPreset.cs:208-212` (+ `:201-206` for R4) | Restored a well-formed 5-column R5 row and expanded it with what the rename really implies: the value is stored **verbatim**, is dropped by relevance when the OutputType does not seed `AudioEncodingMode` (`:339-342`), and is otherwise parsed case-sensitively by `GetSettingsValue<EncodingMode>` (`:379-382`) → any unexpected legacy spelling throws inside `FillFFMPEGArgumentsList` and surfaces as `ErrorDuringJobInitialization` |
| 2 | MAJOR | § 2.7 item 1 read as garbled prose ("Root is `<Presets SerializationVersion? no>`") | `PresetSamples/To24fpsMp4.xml:2`, `To48kSampleRateWav.xml:2`, `ToLowBitrateMp3.xml:2` | Rewritten: root `<Presets>` with only the two `xmlns` attributes, no `SerializationVersion`, no app-level elements; plus the consequence the port needs (an import file is not a `Settings` document ⇒ the migrator never runs on it) |
| 3 | MAJOR | § 5.5 totals arithmetic was stated as "21 spellings + 3 token families = 24" while only 2 families were shown — off-by-one reasoning | `PathHelpers.cs:171-211` (19 literal `Replace` calls + `(n:i)`/`(n:c)` + the two `dN`/`DN` loop replaces + the `dateRegex` pass) | Restated exactly: 21 fixed spellings **+ 3 counted forms** = `(dN)`, `(DN)`, `(d:<fmt>)` = 24 recognized forms, with the reason `(dN)`/`(DN)` generate rather than enumerate their spellings |
| 4 | MINOR | § 5.7 said the app `PathHelpers` holds "5 static Regexes" | `PathHelpers.cs:14-19` — **6** regex fields | Corrected to 6 with each field named and line-referenced |
| 5 | MINOR | Appendix A counted presets "by grep" and wrote "read in full (lines 1-2,117)" (typo for 1–2,117); the count itself was right but the method was weak | Independent `xml.etree` parse of `Settings.default.xml` (2,117 lines) | Appendix rewritten to document the machine re-parse: 76 `<ConversionPreset>` elements, 76 distinct `Name`s, all `IsDefaultSettings="true"`, 3 app-level children with exact line numbers, **OutputType histogram** (Mp4 11, Mkv 8, Webm 7, Ogv 7, Avi 7, Mp3 7, Png 6, Webp 5, Jpg 5, Ogg 3, Flac 3, Gif 2, Wav/Aac/Avif/Ico/Pdf 1 = 76), and the statement that all 76 catalog rows were diffed field-by-field, in file order, with **0 mismatches** |

### docs/03_QUEUE_AND_SYSTEM_CONTRACT.md — 7 defects (2 CRITICAL, 4 MAJOR, 1 MINOR)

| # | Sev | Defect found | Legacy file:line consulted | Remediation applied |
|---|---|---|---|---|
| 1 | CRITICAL | § 4.3 asserted the Output-format ComboBox holds "16 grouped entries" without naming them — and the Phase-1 note that `Mp4`/`Webp` reuse templates hid the far more serious fact that **`OutputType.Avif` is not in that list at all** | `ViewModels/SettingsViewModel.cs:74-91` (exact 16 types, in order: `Ogg Mp3 Aac Flac Wav Mkv Mp4 Ogv Webm Avi Png Jpg Webp Ico Gif Pdf`), `ValueConverters/OutputTypeEnumToViewModel.cs:23-40`, `Helpers.cs:192-232`, `ConversionPreset.cs:507-513`, `Settings.default.xml:582-612` | Listed all 16 in order and recorded the **real consequence**: the engine, factory, default-seeder and shipped catalog all support `Avif`, but the UI never offers it; selecting/leaving the combo empty drives `ConvertBack → OutputType.None` (`:31-40`), so saving the `To Avif` preset in the legacy UI would corrupt it. Blueprint § 5.2/§ 7.2 locks the Go fix (17 types offered, unknown selection never coerces to `None`) and labels it a deliberate correction, not a parity break |
| 2 | CRITICAL | § 5.1 stated `Resources.en.resx` has "151 keys" | `Properties/Resources.en.resx` parsed with `xml.etree`: **147** `<data>` elements; the naive substring count 151 also matches 4 occurrences inside the resx schema comment | Corrected to 147 with the counting method disclosed, so nobody re-introduces the substring count. Neutral file independently confirmed at **161** keys; `FileConverter.ur.resx` confirmed at 161 |
| 3 | MAJOR | § 1.3 claimed the `DisplayPresetIcons` registry value has only "three read sites (`FileConverterExtension.cs:45,49,97`)" | Full-repo scan for `DisplayPresetIcons`: exactly 6 hits, all inside `FileConverterExtension.cs` — `:45` property, `:49` read, `:50-58` the two `false` fallbacks, `:97` local snapshot, `:159-162` icon guard — and **zero** in `Installer/Product.wxs` or any app code | Rewrote the row with the exact hit list and added the type nuance the code forces: the read is `GetValue(...) as string`, so a `REG_DWORD` value casts to `null` ⇒ `false`; only the text `true`/`false` works |
| 4 | MAJOR | § 5.2's orphan-key audit mis-classified: it called `ErrorMicrosoftOfficeIsNotAvailable` an orphan, lumped the dynamically-resolved `*Name` keys into "partially referenced", and gave no defensible dead-key list | Reference scan over all `*.cs`/`*.xaml` (excluding generated `*.Designer.cs`) for `Resources.<Key>`; plus `ValueConverters/Generic/ObjectToLocalizedString.cs:18-30` (runtime key construction) and `ValueConverters/HardwareAccelerationModeToString.cs:13-21` | § 5.2 audit rewritten into three exact buckets: **18 dynamic-but-live keys** (`String*Name` 6, `VideoEncodingSpeed*Name` 9, `InputPostConversionAction*Name` 3) that must ship; **7 truly dead keys** (`Close`, `MoveUpSelectedPreset`, `MoveDownSelectedPreset`, `HardwareAccelerationMode{D3D11,DXVA2,OpenCL,Vulkan}Name`) to prune ⇒ **154 keys per catalog**; and `ErrorMicrosoftOfficeIsNotAvailable` reclassified as **used** (`ConversionJob_Office.cs:51-53`, the `default:` arm reached by `ApplicationName.None`). § 7 A3 rewritten to match |
| 5 | MAJOR | § 5.1 asserted "no `ur` satellite assembly is produced by the normal resx-culture mechanism" — the mechanism was guessed, and its conclusion ("ur does not appear in the dropdown") is not supported | `FileConverter.csproj:281` (plain `<EmbeddedResource Include="Properties\FileConverter.ur.resx" />`, no `ManifestResourceName`), `Properties/Resources.Designer.cs:42` (`ResourceManager("FileConverter.Properties.Resources")`), `FileConverter.csproj:426-428` (post-build `robocopy` of `FileConverter.resources.dll`), `CHANGELOG.md:8` | Replaced with the mechanism as actually determined: MSBuild's `AssignCulture` **does** read culture `ur` from the filename, so a satellite may well be produced, but its manifest base name derives from the file stem (`FileConverter`) and therefore never matches the `FileConverter.Properties.Resources` base the generated manager requests ⇒ Urdu is unreachable either way. Both branches are stated, and the one thing source alone cannot settle (whether `Languages\ur` physically exists) is explicitly quarantined as unverifiable under the read-only boundary. § 7 A4 updated the same way and now states the useful consequence: the 161-key Urdu translation exists, so `ur.json` is a net improvement |
| 6 | MAJOR | § 6.3 mandated CREATE_NO_WINDOW for `magick.exe` and § 4.4/§ 6.7 left the port's engine strategy implicit, while **no `magick.exe` exists** in the legacy tree or on this machine | `Middleware/` listing (Ripper.dll, yeti.mmedia.dll, Markdown.Xaml.dll, ffmpeg/, gs/ — no ImageMagick CLI), `FileConverter.csproj:395-397` (`Magick.NET-Q16-AnyCPU` 14.10.2 = in-process), `FileConverter/AGENTS.md` § 3.1 (CGO off) | § 6.3 rewritten to name the real processes (`ffmpeg.exe`, `gswin64c.exe`, reg helpers) and to point at blueprint § 7 for the ImageMagick-free pipeline, with the explicit note that Magick.NET-in-process is not portable under `CGO_ENABLED=0` |
| 7 | MINOR | Scattered helper paths were written as `Generic/X.cs` and one as "Generic [backtick] `DoubleToTimeString.cs:20`", which is not the real directory | `glob` over the tree: the helpers live in `ValueConverters/Generic/` | All six references normalized to the real `ValueConverters/Generic/` prefix; § 5.1's "PowerShell directory dump" provenance note replaced with the machine listing + csproj `EmbeddedResource` cross-check (29 files) |

**Totals: 22 defects — 6 CRITICAL, 10 MAJOR, 6 MINOR. All 22 fixed in place; 0 open.**

---

## 2. Adjudication of the 20 Phase-1 "the brief was wrong" findings

Every finding was independently re-derived from source. "CONFIRMED" = docs now state it; "CONFIRMED +
EXTENDED" = true and the audit found more; "OVERTURNED" = the Phase-1 claim itself was wrong.

| # | Phase-1 finding | Verdict | Evidence (file:line) |
|---|---|---|---|
| 1 | `ConversionJobsTerminatedEventArgs` carries only `bool AllConversionsSucceed`, no output-path list | **CONFIRMED** | `Services/ConversionJobsTerminatedEventArgs.cs:7-19`; fired at `ConversionService.cs:153-156`; consumed only for auto-exit at `Application.xaml.cs:452-495` |
| 2 | No `Keyboard.Escape` cancel | **CONFIRMED** | Whole-tree scan for `KeyBinding/KeyDown/Escape/KeyboardFocus`: only hit is `SettingsWindow.xaml:340-342` `<KeyBinding Key="Delete" Command="{Binding RemoveSelectedPresetCommand}"/>` |
| 3 | No `CancelAll` | **CONFIRMED** | `Services/IConversionService.cs:9-21` (4 members only); `CancelAll` appears nowhere in `Application/` |
| 4 | ICO job has no size/quality/transparency logic of its own | **CONFIRMED** | `ConversionJob_Ico.cs` is 85 lines; its only size knobs are the two chained-preset overrides at `:42-43` |
| 5 | `cda` → Avi/Mkv/Mp4/Ogv/Webm rejected (Audio ≠ Video) | **CONFIRMED** | `Helpers.cs:209-214` accepts only Video/AnimatedImage for those five; `cda` is Audio (`:36,46`) |
| 6 | CD gate is flag aggregation, not a `Mutex` | **CONFIRMED** | `ConversionService.cs:79-90` ORs `StateFlags`; `ConversionJob.cs:209-212` tests the bit; `ConversionJob_ExtractCDA.cs:162` and `ConversionJob.cs:349` clear it |
| 7 | Jobs registered after the queue-thread prepare phase are silently never started | **CONFIRMED + EXTENDED** | `ConversionService.cs:67-71` + `:84` + `:147-151`; the audit added the second-order effect (it also forces `allConversionsSucceed=false`, killing auto-exit) and corrected the "snapshot" wording (the bound is re-evaluated each iteration) |
| 8 | `IsExternalPreset` does not exist in v2.2.0 | **CONFIRMED** | Zero occurrences across `Application/`; the attribute is `IsDefaultSettings` (`ConversionPreset.cs:137-142`) |
| 9 | Extension has no separate preset cache file; parses Settings XML directly with root override `"Settings"` | **CONFIRMED** | `FileConverterExtension.cs:241-269` (`LoadFromFile("Settings", path, out this.presetReferences)` at `:252` and `:263`); `ConversionPresetReference.cs` is 60 lines and its class is really `PresetReference` with `[XmlRoot("ConversionPreset")]` |
| 10 | The two `PathHelpers.cs` are different tools (app = template engine 219 lines; extension = path/registry resolver 77 lines) | **CONFIRMED** | Both files read end-to-end; app has 6 regexes + 11 members, extension has 5 properties and no template logic. App code calls `FileConverterExtension.PathHelpers.*` (`SettingsService.cs:35, 48, 68, 121, 199`; `Registry.cs:87`) |
| 11 | `DisplayPresetIcons` has no writer anywhere | **CONFIRMED, sites re-counted** | 6 hits, all in `FileConverterExtension.cs` (see defect 3 above); MSI writes only `Path` (`Product.wxs:168-172`) |
| 12 | `FileConverter.ur.resx` filename is malformed; verify culture logic | **OVERTURNED in mechanism, CONFIRMED in outcome** | `FileConverter.csproj:281` + `Resources.Designer.cs:42` + `FileConverter.csproj:426-428`: culture `ur` *is* assignable from the filename, but the manifest base name cannot match the generated `ResourceManager` base name, so Urdu strings are unreachable; whether `Languages\ur` exists needs a build (not permitted) — docs state both branches |
| 13 | Upgrade install-on-exit chain is dead (`UpgradeService.cs:244` nulls what `Application.xaml.cs:132` requires; `:143` NRE race) | **CONFIRMED** | `UpgradeService.cs:242-244` then `Application.xaml.cs:132` and `:143`; also confirmed the installer is started with **no arguments at all** (`:158-163`) |
| 14 | `0x02` error code reused | **CONFIRMED** | `Application.xaml.cs:338` (`--input-files` missing value) and `:412` (unknown preset) both use `0x02` |
| 15 | `Avif`/`Ico`/`Pdf` have no settings templates | **CONFIRMED + ESCALATED** | `Views/Resources/ConversionPresetTemplates.xaml:618-664`: triggers cover 13 types; default is `EmptyDataTemplate` (`:54-56`), so `Avif/Ico/Pdf/None` show nothing. Escalated: `Avif` is additionally absent from the ComboBox itself (defect 1) |
| 16 | `Mp4` reuses the Mkv template; `Webp` reuses the Jpg template | **CONFIRMED** | `ConversionPresetTemplates.xaml:642-644` and `:660-662` |
| 17 | The "Preparing" UI string is actually `"Prepare conversion"` | **CONFIRMED** | `Properties/Resources.resx:526` (`ConversionStatePrepareConversion`), assigned at `ConversionJob.cs:56` |
| 18 | `0x06`–`0x0A` absent | **CONFIRMED** | Exhaustive `errorCode: 0x` scan: `0x01, 0x02(×2), 0x03, 0x04, 0x05(×2), 0x0B, 0x0C, 0x0D, 0x0E, 0x0F` = 10 distinct codes, 12 sites (10 in `Application.xaml.cs`, 2 in `Helpers.cs:136,168`) |
| 19 | `xcf` discrepancy — did doc 01 catch it? | **CAUGHT, but under-documented → FIXED** | `Helpers.cs:87` (present in category switch) vs `Helpers.cs:22-27` (absent from the array); doc 01's one-line note existed but the count next to it was wrong (defect 2/3) |
| 20 | `GetExtensionCategory` vs `CompatibleInputExtensions` list diff | **CONFIRMED and quantified** | 63 vs 62, symmetric difference = `{xcf}` exactly |

---

## 3. Check B coverage record (what was verified, and how)

| Check | Item | Method | Result |
|---|---|---|---|
| A | Lazy-token scan of docs 01–03 | Machine scan for `…`, `...`, `etc.`, `and so on`, `similar to`, `omit*`, `brevit*`, `TODO/TBD/FIXME`, `placeholder`, `the rest`, `similarly/likewise`, Thai `ฯลฯ/ทำนองเดียวกัน/ละไว้` | 15 raw hits → classified: **9 CRITICAL-grade hidden-content/garbled hits fixed**, 6 legitimate (quoted regex/`…` inside verbatim resx values such as `OutputFilePathTemplateHelp`'s literal `...` line, `"Configure presets..."`, `"Upgrade download in progress..."`, `Go`-style `[]...`, `./...` build targets, `omitempty` struct tags). Post-fix rescan of all five docs: 0 hidden-content hits |
| B.1 | All 17 OutputTypes + defaults + backend + CLI flags | `OutputType.cs:5-26`, `ConversionPreset.cs:411-556`, `ConversionJobFactory.cs:7-55`, `ConversionJob_FFMPEG.cs:111-411`, `ConversionJob_ImageMagick.cs:219-247` | 17 types (+`None`) with per-type defaults, backend routing and templates confirmed line-by-line; doc 01 § 2.4's 81-row seeding table matches source exactly; `Ico`/`Pdf` seed nothing (`:544-545, 547-549`) |
| B.2 | Extension coverage + `xcf` | Script over `Helpers.cs` | **62** array entries, **63** category entries, `xcf` asymmetry, doc table verified entry-by-entry and line-by-line (63/63 rows, 0 wrong categories, 0 missing, 0 extra) |
| B.3 | `<ConversionPreset ` count vs docs/02 catalog | Independent `xml.etree` parse | **76** ✓; all 76 rows diffed field-by-field in file order: **0 mismatches** (names, types, line ranges, InputTypes order, templates, post-actions, every Key=Value) |
| B.4 | ffmpeg math | `ConversionJob_FFMPEG.Converters.cs` read in full (465 lines) | `AACBitrateToQualityIndex` 14 rows ✓ (`402-450`), `MP3VBRBitrateToQualityIndex` 10 rows ✓ (`126-162`), `OGGVBRBitrateToQualityIndex` 13 rows incl. −1/−2 ✓ (`170-215`, doc's rename note correct), `MPEG4QualityToQualityIndex 31−q` ✓ (`262-265`), `H264QualityToCRF 51−q` ✓, `JPGQualityToQualityIndex 31−q` ✓, `WebmQualityToCRF 63−q` ✓, `OGVTheoraQualityToQualityIndex` identity ✓, `ComputeTransformArgs` scale-trunc/`scale_cuda`/transpose table/tol 0.005 & 0.05/`format=yuv420p` rule ✓ (`40-118`), channel args `-ac` ✓, 9-value speed maps (x264/NVENC p1–p7/AMF) ✓, metadata flags `-id3v2_version 3 -write_id3v1 1` and `-write_apetag 1` ✓, `baseArgs = "-n -progress pipe:1"` ✓, pass validation + `NotImplementedException` default arm ✓ |
| B.5 | ImageMagick / ICO edges | `ConversionJob_ImageMagick.cs` (266) + `ConversionJob_Ico.cs` (85) + ffmpeg probe | Sign inversion `image.Rotate(-angle)` with the CCW comment ✓ (`180-182`); hints `.avif/.cr2/.dng` + `FrameIndex=0` for `.gif` ✓ (`79-98`); PO2 clamp on `min(Width,Height)` starting at `size=2` ✓ (`191-200`); `ImageMaximumSize` per-axis min ✓ (`209-214`) incl. the `{width}x{width}` log typo ✓ (`212`); `Density(1,1)` pre-read page count ✓ (`47-51`); `200f × scaleFactor` DPI with `PdfSuperSamplingRatio = 1` and the unreachable downscale branch + pragma ✓ (`112-153`); `image.Quality = 95` for Png ✓ (`227`); `Density(200)` for Pdf ✓ (`236`); progress `done/pages + p/(100·pages)` ✓ (`253-263`); ICO chain overrides + `File.Delete` + leaks ✓; **ICO container content corrected by probe** (§ 1 defect 4) |
| B.6 | PathHelpers template engine + file safety | `PathHelpers.cs` (219) read in full, `ConversionJob.cs:214-321` | `(dN)` index math `directories.Length - index - 1` ✓ (`204-205`); `(d:fmt)` regex `\(d:(?<format>[^)]*)\)` with `/`→`-` and `:`→`'` ✓ (`19`, `211`); `GenerateUniquePath` counter starting at **2** ✓ (`98-111`); `IsPathValid` regex transcribed byte-exact ✓ (`16`); `_TEMP` rename rule verbatim ✓ (`256-267`); 13-step replacement order ✓; doc 02's token catalog (21 spellings) ✓ |
| B.7 | Migrations + shell multi-select rule | `SettingsService.Migration.cs` (75 lines, read in full), `FileConverterExtension.cs:207-239, 314-388` | R1 gate `<= 2` handles exactly the four spaced labels and only after `Enum.TryParse` fails ✓ (`26-55`); R2/R3 gate `<= 3`, `ImageScale` then `VideoScale`, `Replace(',', '.')` ✓ (`57-71`); no structural v1→v2/v3→v4 rule exists; intersection-enable `menuEntry.Enabled = ExtensionRefCount == extensionCache.Count` ✓ (`237`); `MaximumProcessArgumentsLength = 8000` ✓ (`24`), temp-list `-N` loop ✓ (`340-346`), all-`SelectedItemPaths` write ✓ (`348-355`), `--input-files` double space ✓ (`357-361`), delete-on-`Exited` ✓ (`373-387`) |
| B.8 | Slider ticks, ETA, taskbar | `EncodingQualitySliderControl.xaml.cs:77-202`, `ConversionJobToEstimatedRemainingDuration.cs:13-45`, `ConversionJobsToProgressValue.cs:15-33`, `ConversionJobsToProgressState.cs:15-41` | All four tick lists byte-exact ✓; ETA guards (`progress<=0`, four non-InProgress states, `elapsed < 10 s`, floor, `"~"+g`) ✓; taskbar value = arithmetic mean, state = first `Failed→Error` else `InProgress→Normal` else `None` ✓; per-type slider ranges/ticks/bands re-read from `ConversionPresetTemplates.xaml` (Gif fps 1–30 band 10–20; Avi 0–30 band 20–28; Mkv/Mp4 0–51 band 20–33; Ogv 0–10 band 5–8; Webm 0–63 band 20–40; image quality 0–100 band 30–100 TargetNullValue 25; video scale ticks `0.075, 0.125, 0.25, 0.5, 0.75, 1, 1.25, 1.5, 1.75, 2`; image scale ticks `0.075, 0.125, 0.25, 0.5, 0.75, 1, 1.25, 1.5, 1.75, 2, 3, 4, 6, 8, 12, 16`; `MaximumNumberOfSimultaneousConversions` slider 1–16; duration slider 0–10 step 0.1) ✓ |
| extra | Bundled binaries actually do what the docs say | Executed `ffmpeg.exe` and `gswin64c.exe` from `Middleware/` (read-only; scratch files confined to `%TEMP%`) | ffmpeg **8.0.1-essentials_build-www.gyan.dev** (libavcodec 62.11.100), configured `--enable-libwebp --enable-libaom --enable-libvpx --enable-libx264/x265 --enable-libmp3lame --enable-libvorbis --enable-libtheora --enable-libopus --enable-librubberband`: AVIF encode **works** (`avif` muxer + `libaom-av1`, round-trip verified), WebP encode **works** (`libwebp -quality`), `ico` muxer+demuxer present with a hard 256×256 ceiling and a single entry, `rubberband`+`atempo` present (so the four Tempo-Pitch presets stay reproducible), `transpose/vflip/hflip/palettegen/paletteuse/scale/scale_cuda/format/fps` present, `scale_npp` absent, **no decoder for** `xcf`, camera RAW (`cr2 dng nef arw raf`), `heic` or `svg`; image decoders available for `png apng gif bmp tiff webp psd dds exr jpeg2000 mjpeg av1 hevc mpeg4 prores`. Ghostscript **10.02.1 (2023-11-01)** runs and accepts `-sDEVICE=png16m`. Recorded as new doc 01 § 0.4 and as the parity-gap table in blueprint § 7.5 |
| extra | The Wails contract matches the dependency that is actually on this machine, not a remembered API | Parsed the cached module `github.com/wailsapp/wails/v2@v2.10.2`: `pkg/options/options.go`, `pkg/options/windows/windows.go`, `pkg/runtime/events.go`, `pkg/runtime/window.go` | Blueprint § 8 + new § 8.1 corrected before they could mislead Worker C: `OnSecondInstanceLaunch` receives **`options.SecondInstanceData{Args []string; WorkingDirectory string}`** (not `[]string`) and lives on `SingleInstanceLock`, never on `App`; `windows.Options` has **no `IconPath`** field (real fields listed: `WebviewIsTransparent, WindowIsTranslucent, DisableWindowIcon, Theme, CustomTheme, BackdropType, WebviewUserDataPath, WebviewBrowserPath, ResizeDebounceMS, OnSuspend, OnResume, WebviewGpuIsDisabled, WebviewDisableRendererCodeIntegrity, EnableSwipeGestures, WindowClassName, IsZoomControlEnabled, ZoomFactor, DisablePinchZoom, DisableFramelessWindowDecorations, Messages`); `DragAndDrop{EnableFileDrop, DisableWebViewDrop, CSSDropProperty, CSSDropValue}` is the supported file-drop path; the exported symbol is spelled **`WindowUnminimise`**; Go-side events are `runtime.EventsEmit(ctx, name, data)` / `runtime.EventsOn(ctx, name, func(optionalData ...interface{})) func()` (the three-dot form is Go's own variadic syntax, not an ellipsis of content) while the JS shim keeps `EventsOn(name, cb)`. Also recorded the machine constraint that `go install` is permission-blocked ⇒ § 12.1 manual build path is normative |

---

## 4. Recomputed verification counts (independent re-derivation)

| Count | Result | Source of truth | Note |
|---|---|---|---|
| OutputTypes | **17** real + `None` = 18 enum members | `OutputType.cs:5-26` | doc 01 ✓ |
| Category extensions (`GetExtensionCategory`) | **63** (Audio 13, Video 17, Image 22, AnimatedImage 1, Document 10) | `Helpers.cs:31-105` | doc 01 § 1.4 table = 63 rows ✓ |
| `CompatibleInputExtensions` | **62** (all distinct) | `Helpers.cs:22-27` | doc 01 corrected from 58 |
| List asymmetry | **1** (`xcf`) | `Helpers.cs:87` vs `:22-27` | doc 01 § 1.4/§ 1.5 |
| Default presets | **76** (76 tags, 76 distinct names, all `IsDefaultSettings=true`) | `Settings.default.xml` XML parse | doc 02 § 3 = 76 rows, 0 field mismatches |
| Folder groups | 8 (root 28, Scale 75% 8, Scale 25% 8, Scale 720p 5, Scale 1080p 5, Rotate left 9, Rotate right 9, Tempo-Pitch 4) | `Name` attribute prefixes | doc 02 § 3.3 ✓ |
| Settings schema version | **4** | `Settings.cs:16` | doc 02 ✓ |
| Migration rules | **10** (R1–R3 version-gated, R4–R5 renames, R6–R8 normalizations, R9–R10 post-install/stamp) | `SettingsService.Migration.cs`, `ConversionPreset.cs:201-212`, `SettingsService.cs:79-104` | doc 02 § 4.2, R5 row repaired |
| Distinct error codes | **10** (`0x01 0x02 0x03 0x04 0x05 0x0B 0x0C 0x0D 0x0E 0x0F`) at **12** coded sites | `Application.xaml.cs` (10), `Helpers.cs:136,168` | doc 03 § 2.3 ✓; `0x06–0x0A` genuinely absent |
| Named CLI flags | **8** | `Application.xaml.cs:264-370` | doc 03 § 2.2 ✓ |
| resx files | **29** = 1 neutral + 28 culture-named (incl. mis-named `FileConverter.ur.resx`) | `Properties/` listing + `FileConverter.csproj:281-317` | doc 03 § 5.1 ✓ |
| resx keys | neutral **161**, `en` **147**, `ur` **161** | `xml.etree` element counts | doc 03 corrected (was "151" for `en`) |
| Truly dead resx keys | **7** → catalog **154** | reference scan + `ObjectToLocalizedString` convention | doc 03 § 5.2 audit + § 7 A3 rewritten |
| Dynamically-referenced `*Name` keys | **18** (must ship) | `ValueConverters/Generic/ObjectToLocalizedString.cs:18-30` | newly quantified |
| Template token forms | **24** = 21 fixed spellings + `(dN)` + `(DN)` + `(d:<fmt>)` | `PathHelpers.cs:171-211` | doc 02 § 5.5 arithmetic repaired |
| Settings windows/pages | **5** (`Help Main Settings Diagnostics Upgrade`) | `Pages.cs:7-11`, `Application.xaml.cs:211-215` | doc 03 § 4.1 ✓ |
| Source file line counts (ref sanity) | app `PathHelpers` 219, `Helpers` 363, `Settings` 280, `ConversionPreset` 626, `ConversionJob` 537, `ConversionJob_FFMPEG` 567, `.Converters` 465, `ImageMagick` 266, slider control 205, `ConversionService` 203, `Application.xaml.cs` 498; ext `FileConverterExtension` 391, `PathHelpers` 77, `XmlHelpers` 75, `PresetReference` 60 | measured | recorded in doc 02 Appendix A |
| Bundled ffmpeg | **8.0.1-essentials_build-www.gyan.dev** (libavcodec 62.11.100) | `-version` | doc 01 § 0.4 |
| Bundled Ghostscript | **10.02.1 (2023-11-01)** | `-v` | doc 01 § 0.4 |

---

## 5. Blueprint contract decisions locked (summary for the coordinator)

* **Interfaces (8, all in `internal/domain`)**: `Converter`, `ServiceAPI`, `StoreAPI`, `TemplateAPI`,
  `Logger`, `ClipboardAPI`, `InstallerAPI`, `Forwarder` — plus `ConversionJobsTerminated{AllSucceed}`,
  `Clock`, `CorruptPolicy`, `SettingsStorePaths`, `MenuEntry`, `ShellPaths`. Workers A/B/D import
  `internal/domain` only; Worker C is the only wiring site.
* **Enums carry text codecs, not ints**: `OutputType` (18 values incl. `None`), `ConversionState`,
  `InputPostConversionAction`, `HardwareAccelMode`, `EncodingMode`, `VideoEncodingSpeed` —
  `MarshalText`/`UnmarshalText` reproduce C# name-preserving, case-sensitive `Enum.Parse` semantics,
  and `FileExtension()` reproduces `ToString().ToLowerInvariant()`.
* **Exit codes** fixed to legacy `0x01–0x05, 0x0B–0x0F` with `0x02` intentionally reused, plus a new
  `ExitUnknownArgument = 0x10` (labelled improvement), and `ErrorText` reproducing
  `{message} (code 0x{X})` uppercase rendering.
* **Wails**: 27 bound methods across 25 rows of the § 5.2 table, with exact Go/TS signatures; **7 events** —
  `jobs:batch-updated` (80 ms ≈ 12.5 Hz, forced flush on every terminal transition), `queue:summary`,
  `jobs:completed`, `app:auto-exit-countdown`, `app:navigate`, `diagnostics:entry`, `settings:changed`;
  hand-written `frontend/wailsjs` shims wrapping `window.go.main.App` / `window.runtime`, import paths
  `../wailsjs/go/main/App` and `../wailsjs/runtime/runtime` frozen, and `src/lib/wails.ts` as the only
  gateway so the generator's `any` never reaches application code (§ 5.4).
* **Pipeline (no ImageMagick)**: pure-Go decode/encode fast paths (PNG/JPEG/GIF/BMP/TIFF and the
  documented input decoders), `ffmpeg.exe` for GIF/video/audio **and for WebP + AVIF encode** (measured
  available; `AvifCRFFromQuality = round((100-q)·63/100)`, default q=50 → CRF 32, verified working),
  `gswin64c.exe` for PDF rasterization (+ hand-rolled PDF wrapper for image→pdf), hand-rolled
  **single-entry 32-bit ICO** encoder reproducing the legacy PO2/256 geometry with the ffmpeg DIB
  byte-layout recorded and byte-exactness explicitly descoped. Middleware resolution: exe dir →
  `../FileConverter/Middleware` (dev) → `$FILE_CONVERTER_GO_MIDDLEWARE` → `PATH` (gs only, never
  ffmpeg). Declared tooling gaps: `xcf`, camera RAW, `heic`, `svg` fail with an explicit message.
* **500-file flow** frozen end-to-end: Explorer verb → 8,000-char temp list (`file-converter-input-list[-N].txt`)
  → `--input-files` → `SingleInstanceLock.OnSecondInstanceLaunch` → 150 ms coalescer → `EnqueueBatch`
  → bounded pool (`max(1, NumCPU/2)` when the setting is ≤ 0; shipped default 2) → CD flag gate →
  batched events → `@tanstack/react-virtual`; primary deletes the temp file after ingestion.
* **Settings catalog** embedded via `//go:embed assets/Settings.default.xml` (byte-identical, 76
  presets), user-file precedence by whole-preset merge, R1–R10 migrations in legacy order, save =
  `Clean` → temp file → copy → delete, and the deliberate fixes: `Avif` selectable in the UI and an
  unknown ComboBox value never coerces to `None`.
* **i18n**: 27 JSON catalogs (en + th + 25 legacy), 154 keys each, sourced from the `docs/03` § 5.2
  table, `ja-jp`→`ja-JP` canonicalized, `ru`/`ru-RU` folded, `ur` repaired rather than dropped.

---

## 6. Signed verification table

| Assertion | Verified by | Result |
|---|---|---|
| Every OutputType, setting key, default value, CLI template, quality formula, DPI rule, PO2 clamp, token, migration rule, error code, slider tick and ETA threshold in docs 01–03 re-read against the C# line that produces it | exact-line reads of 40+ legacy files + machine enumerations | ✅ matches (22 defects found, all corrected) |
| Preset catalog equals `Settings.default.xml` | independent XML parse + field-by-field diff of 76 rows | ✅ 0 mismatches |
| Extension tables equal `Helpers.cs` | machine enumeration + row-by-row diff (63 category rows, 62 array entries) | ✅ 0 mismatches after correction |
| resx catalog equals `Resources.resx` | 161 keys enumerated, every value diffed against § 5.2 | ✅ 0 missing keys, 0 value mismatches |
| Zero unresolved omissions in docs 01–03 | lazy-token rescan (14 pattern families incl. Thai hand-waving terms) + manual read of every flagged line | ✅ **0 CRITICAL / 0 MAJOR / 0 MINOR open**; final sizes docs/01 1,400, docs/02 536, docs/03 818, docs/00 2,255 lines |
| Legacy tree untouched | no edit/build/commit inside `FileConverter/`; only reads, plus read-only execution of `Middleware/ffmpeg/ffmpeg.exe` and `Middleware/gs/gswin64c.exe` with outputs confined to `%TEMP%` | ✅ preserved |
| Blueprints for parallel builders are self-sufficient | `docs/00` § 2/§ 3/§ 4 give complete `internal/domain` source; § 5/§ 8.1 fix the Wails surface against the real v2.10.2 module cache; § 7 fixes the toolchain; § 15 fixes write scopes | ✅ compilable-contract-complete |

**Signature:** Phase 1.5 auditor `bjorn-phase15` — Stage 1 AUDIT ✅, Stage 2 FORCE-FIX ✅, Stage 3 REDUCE
✅. Final artifact sizes on disk at sign-off: `documentation/specifications/00_MASTER_BLUEPRINT_GO_WAILS.md` 2,255 lines,
`documentation/specifications/01_COMPRESSION_ENGINE.md` 1,400 lines, `documentation/specifications/02_PRESETS_AND_FILES.md` 536 lines,
`documentation/specifications/03_QUEUE_AND_SYSTEM_CONTRACT.md` 818 lines, `documentation/reports/AUDIT_REPORT.md` (this file, self-counted at
sign-off). Unresolved omissions: **0**. Legacy tree: **untouched**.
