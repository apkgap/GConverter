# 01 — Compression / Conversion Engine Specification

Phase-1 reverse-engineering output for File Converter v2.2.0 (C#, `Application/FileConverter/`).
Every path below is relative to `FileConverter/`. Every enum value, formula, string literal,
regular expression, CLI-argument template and default value is transcribed verbatim from the
legacy source; line numbers refer to the files as they exist in this repository snapshot.

Scope note: the output-file-name token engine — every token spelling (`(p)`, `(path)`, `(f)`, `(F)`,
`(o)`, `(O)`, `(i)`, `(I)`, `(d0)` through `(dN)`, `(DN)`, `(n:i)`, `(n:c)`, `(p:d|m|v|p)` plus aliases, and
`(d:<date-format>)`) — its replacement order, its edge cases and its UI validation messages are
specified in full in `documentation/specifications/02_PRESETS_AND_FILES.md` § 5. This document records only where the token
engine is invoked from the conversion engine (`ConversionPreset.GenerateOutputFilePath`,
`PathHelpers.GenerateFilePathFromTemplate`, called once per output slot from
`ConversionJob.PrepareConversion`, `ConversionJobs/ConversionJob.cs:247` — see § 2.5 and § 5.2).

Bundled-binary inventory and runtime discovery are in Section 0.

---

## 0. Bundled binaries and how the engine locates them at runtime

### 0.1 Middleware directory contents (file listing only; binaries never opened)

| File | Size (bytes) | Reference | Used by |
|---|---|---|---|
| `Middleware/Ripper.dll` | 28,672 | `FileConverter.csproj:76-79` (AssemblyName `Ripper, Version=1.0.5806.33932`) | `ConversionJob_ExtractCDA` (`Ripper.CDDrive`), `PathHelpers.IsOnCDDrive` (`Application/FileConverter/PathHelpers.cs:41`) |
| `Middleware/yeti.mmedia.dll` | 45,056 | `FileConverter.csproj:97-99` | `WaveLib.WaveWriter` + `WaveFormat` used by the CDA job (`ConversionJobs/ConversionJob_ExtractCDA.cs:11,18,148-151`) |
| `Middleware/Markdown.Xaml.dll` | 28,160 | `FileConverter.csproj:72-74` | UI (changelog rendering), not the engine |
| `Middleware/ffmpeg/ffmpeg.exe` | 99,264,000 | copied next to the app exe by PostBuildEvent | launched by all FFMPEG jobs |
| `Middleware/ffmpeg/LICENSE` | 35,821 | redistribution license only | — |
| `Middleware/gs/gsdll64.dll` | 24,608,256 | copied next to the app exe by PostBuildEvent | Ghostscript DLL used by Magick.NET PDF rasterization |
| `Middleware/gs/gswin64c.exe` | 93,696 | copied next to the app exe by PostBuildEvent | Ghostscript CLI fallback used by Magick.NET |

`Middleware/` contains the three managed DLLs plus the `ffmpeg/` and `gs/` subdirectories; the DLLs
are deployed to the application directory by the ordinary assembly-reference build step (no
PostBuildEvent entry exists for them).

NuGet `PackageReference`s relevant to the engine (`FileConverter.csproj:392-419`):

| Package | Version | Line(s) | Role |
|---|---|---|---|
| `Magick.NET-Q16-AnyCPU` | 14.10.2 | 395-397 | managed+native ImageMagick for `ConversionJob_ImageMagick`, `ConversionJob_Ico` chain |
| `NetOffice.Word` | 1.7.4.11 | 410-412 | Word COM interop for `ConversionJob_Word` |
| `NetOffice.Excel` | 1.7.4.11 | 404-406 | Excel COM interop for `ConversionJob_Excel` |
| `NetOffice.PowerPoint` | 1.7.4.11 | 407-409 | PowerPoint COM interop for `ConversionJob_PowerPoint` |
| `SharpShell` | 2.7.2 | 413-415 | shell-extension registration (`RegAsm`) — outside engine |
| `CommunityToolkit.Mvvm` | 8.4.0 | 392-394 | `ObservableObject`, `RelayCommand`, IoC locator |
| `Microsoft.Extensions.DependencyInjection` | 10.0.3 | 398-400 | service container |

### 0.2 Post-build copying (deployment contract)

`Application/FileConverter/FileConverter.csproj:421-429`, `PostBuildEvent`:

```
copy /Y "$(SolutionDir)Middleware\ffmpeg\ffmpeg.exe" "$(TargetDir)ffmpeg.exe"
copy /Y "$(SolutionDir)Middleware\gs\gsdll64.dll" "$(TargetDir)gsdll64.dll"
copy /Y "$(SolutionDir)Middleware\gs\gswin64c.exe" "$(TargetDir)gswin64c.exe"
copy /Y "$(ProjectDir)Settings.default.xml" "$(TargetDir)Settings.default.xml"
```

So at runtime the application directory contains `FileConverter.exe`, `ffmpeg.exe`,
`gsdll64.dll`, `gswin64c.exe`, `Settings.default.xml`, plus the managed/NuGet DLLs
(`Ripper.dll`, `yeti.mmedia.dll`, Magick.NET natives, NetOffice assemblies).

### 0.3 Runtime discovery in code

- **ffmpeg**: `ConversionJob_FFMPEG.FfmpegPath` (`ConversionJobs/ConversionJob_FFMPEG.cs:50-57`):
  `Path.GetDirectoryName(Assembly.GetExecutingAssembly().Location)` + `"ffmpeg.exe"` — always next
  to the executing assembly, never on `PATH`, never configurable.
  If missing → `ConversionFailed(Properties.Resources.ErrorCantFindFFMPEG)` + log
  `Can't find ffmpeg executable ({ffmpegPath}). Try to reinstall the application.`
  (`ConversionJob_FFMPEG.cs:70-76`).
- **Ghostscript for Magick.NET**: `ConversionJob_ImageMagick.Initialize`
  (`ConversionJobs/ConversionJob_ImageMagick.cs:30-31`):
  `MagickNET.SetGhostscriptDirectory(applicationDirectory)` where `applicationDirectory` is again
  the executing-assembly directory. This is how PDF rasterization finds `gswin64c.exe`/`gsdll64.dll`.
- **Ripper / yeti.mmedia**: ordinary .NET assembly references (`Ripper.CDDrive`,
  `WaveLib.WaveWriter`, resolved from the application directory by the CLR).
- **Office**: located via the registry `App Paths` keys (see Section 4.4).

---

### 0.4 Measured capabilities of the bundled ffmpeg build (Phase 1.5 probe)

Probed without modifying anything (`ffmpeg -hide_banner -version/-codecs/-muxers/-demuxers/-filters`,
plus real encode/decode round-trips written into `%TEMP%`). Binary identity:
`ffmpeg version 8.0.1-essentials_build-www.gyan.dev`, libavcodec 62.11.100, libavformat 62.3.100,
libavfilter 11.4.100. Configure flags that matter to this port:
`--enable-libwebp --enable-libaom --enable-libvpx --enable-libx264 --enable-libx265 --enable-libmp3lame
--enable-libvorbis --enable-libtheora --enable-libopus --enable-librubberband --enable-libopenjpeg
--enable-amf --enable-nvenc --enable-cuvid --enable-d3d11va --enable-dxva2 --enable-vaapi
--enable-mediafoundation --enable-libzimg --enable-fontconfig --enable-libxml2`.

| Question | Answer (measured) |
|---|---|
| AVIF output possible? | **Yes.** `avif` muxer present; `av1` codec with encoders `libaom-av1 av1_nvenc av1_qsv av1_amf av1_mf av1_vaapi`. Verified round trip: PNG → `-c:v libaom-av1 -crf 32 -b:v 0 -still-picture 1 out.avif` (rc 0) → decode back to PNG (rc 0). |
| WebP encode possible? | **Yes** — `-c:v libwebp -quality N` (0–100) and `-lossless 1`, both verified end to end. |
| ICO possible? | Yes, `ico` muxer **and** demuxer; behaviour and limits in § 4.2 (one entry, BI_RGB DIB by default, ≤256). |
| Image *inputs* decodable by this build | `png apng gif bmp tiff webp psd dds exr jpeg2000 mjpeg av1 hevc mpeg4 prores` — so `psd`, `webp`, `avif`, `tiff`, `bmp`, `dds`, `exr` inputs are reachable without ImageMagick. |
| Image inputs **not** decodable | `xcf`, camera RAW (`cr2 dng nef arw raf`), `heic`, `svg`: no decoder/demuxer in this build. The legacy engine read them through Magick.NET; the Go port must fail them explicitly (`docs/00` § 7.5). |
| Filters the spec depends on | `scale`, `scale_cuda`, `format`, `fps`, `palettegen`, `paletteuse`, `transpose`, `vflip`, `hflip`, `atempo`, `rubberband`, `crop`, `pad`, `hue`, `overlay`, `hwupload` — all present (518 filters total). `scale_npp` absent. |
| `-progress pipe:1` | accepted; progress lines go to **stdout** while § 3.4 parses **stderr** (the legacy finding is unchanged). |

---

## 1. COMPLETE INPUT/OUTPUT COMPATIBILITY MATRIX

### 1.1 `OutputType` enum — verbatim (`Application/FileConverter/OutputType.cs:5-26`)

Declaration order matters: XML attributes store the **name** (`[XmlAttribute] OutputType`,
`ConversionPreset.cs:123-135`), and `GetSettingsValue<T>` uses `Enum.Parse` (case-sensitive).

| Value | Line | | Value | Line |
|---|---|---|---|---|
| `None` | 7 | | `Ogg` | 19 |
| `Aac` | 9 | | `Ogv` | 20 |
| `Avi` | 10 | | `Pdf` | 21 |
| `Avif` | 11 | | `Png` | 22 |
| `Flac` | 12 | | `Wav` | 23 |
| `Gif` | 13 | | `Webm` | 24 |
| `Ico` | 14 | | `Webp` | 25 |
| `Jpg` | 15 | | | |
| `Mkv` | 16 | | | |
| `Mp3` | 17 | | | |
| `Mp4` | 18 | | | |

17 real types + `None`. Output file extension = `outputType.ToString().ToLowerInvariant()`
(`PathHelpers.cs:151`), e.g. `Mp4` → `.mp4`, `Jpg` → `.jpg`, `Ogg` → `.ogg`.

### 1.2 `InputPostConversionAction` enum — verbatim (`Application/FileConverter/InputPostConversionAction.cs:5-11`)

| Value | Line |
|---|---|
| `None` | 7 |
| `MoveInArchiveFolder` | 8 |
| `Delete` | 9 |

### 1.3 Category constants — `Helpers.InputCategoryNames` (`Application/FileConverter/Helpers.cs:344-353`)

| Constant | Exact string | Line |
|---|---|---|
| `Audio` | `"Audio"` | 346 |
| `Video` | `"Video"` | 347 |
| `Image` | `"Image"` | 348 |
| `AnimatedImage` | `"Animated Image"` | 349 |
| `Document` | `"Document"` | 350 |
| `Misc` | `"Misc"` | 352 |

### 1.4 `Helpers.GetExtensionCategory(string extension)` — full mapping (`Helpers.cs:29-108`)

Input: extension **without dot** (callers strip it; note the method itself does **not** lowercase —
see 1.7 quirk Q2). Unmatched extensions fall through to `InputCategoryNames.Misc` (`Helpers.cs:107`).

| Extension (case) | Category | Line |
|---|---|---|
| `aac` | Audio | 33,46 |
| `aiff` | Audio | 34,46 |
| `ape` | Audio | 35,46 |
| `cda` | Audio | 36,46 |
| `flac` | Audio | 37,46 |
| `mp3` | Audio | 38,46 |
| `m4a` | Audio | 39,46 |
| `m4b` | Audio | 40,46 |
| `oga` | Audio | 41,46 |
| `ogg` | Audio | 42,46 |
| `opus` | Audio | 43,46 |
| `wav` | Audio | 44,46 |
| `wma` | Audio | 45,46 |
| `3gp` | Video | 48,65 |
| `3gpp` | Video | 49,65 |
| `avi` | Video | 50,65 |
| `bik` | Video | 51,65 |
| `flv` | Video | 52,65 |
| `m4v` | Video | 53,65 |
| `mp4` | Video | 54,65 |
| `mpg` | Video | 55,65 |
| `mpeg` | Video | 56,65 |
| `mov` | Video | 57,65 |
| `mkv` | Video | 58,65 |
| `ogv` | Video | 59,65 |
| `rm` | Video | 60,65 |
| `ts` | Video | 61,65 |
| `vob` | Video | 62,65 |
| `webm` | Video | 63,65 |
| `wmv` | Video | 64,65 |
| `arw` (Sony RAW) | Image | 67,89 |
| `avif` | Image | 68,89 |
| `bmp` | Image | 69,89 |
| `cr2` (Canon RAW) | Image | 70,89 |
| `dds` | Image | 71,89 |
| `dng` (Adobe RAW) | Image | 72,89 |
| `exr` | Image | 73,89 |
| `heic` | Image | 74,89 |
| `ico` | Image | 75,89 |
| `jfif` | Image | 76,89 |
| `jpg` | Image | 77,89 |
| `jpeg` | Image | 78,89 |
| `nef` (Nikon RAW) | Image | 79,89 |
| `png` | Image | 80,89 |
| `psd` | Image | 81,89 |
| `raf` (Fuji RAW) | Image | 82,89 |
| `tga` | Image | 83,89 |
| `tif` | Image | 84,89 |
| `tiff` | Image | 85,89 |
| `svg` | Image | 86,89 |
| `xcf` | Image | 87,89 |
| `webp` | Image | 88,89 |
| `gif` | Animated Image | 91-92 |
| `pdf` | Document | 94,104 |
| `doc` | Document | 95,104 |
| `docx` | Document | 96,104 |
| `ppt` | Document | 97,104 |
| `pptx` | Document | 98,104 |
| `odp` | Document | 99,104 |
| `ods` | Document | 100,104 |
| `odt` | Document | 101,104 |
| `xls` | Document | 102,104 |
| `xlsx` | Document | 103,104 |
| everything else | Misc | 107 |

Set arithmetic (Phase 1.5 recount, machine-verified against `Helpers.cs`): the switch recognises
**63 distinct extensions** (Audio 13 + Video 17 + Image 22 + Animated Image 1 + Document 10);
`Helpers.CompatibleInputExtensions` holds **62** entries (§ 1.5). The symmetric difference between
the two lists is exactly one element: **`xcf` is in `GetExtensionCategory` (Image, `Helpers.cs:87`)
but absent from `CompatibleInputExtensions`** — every other extension appears in both lists.
Consequence to reproduce: a preset can never be *offered* `xcf` from the Settings UI extension
matrix, yet `xcf` is categorised `Image`, so `CoerceInputTypes` keeps an `xcf` entry that a hand-edited
XML file declares, and `To Gif`/`To Png`/`To Webp`/`To Avif`/`To Jpg`/`To Ico`/`To Pdf` in the shipped
catalog all declare `<InputTypes>xcf</InputTypes>` (`docs/02` § 3 rows 7, 8, 22–28).

### 1.5 `Helpers.CompatibleInputExtensions` — full literal array (`Helpers.cs:22-27`)

```
"3gp","3gpp","aac","aiff","ape","arw","avi","avif","bik","bmp","cda","cr2","dds","dng","doc","docx",
"exr","flac","flv","gif","heic","ico","jfif","jpg","jpeg","m4a","m4b","m4v","mkv","mov","mp3","mp4",
"mpg","mpeg","nef","odp","ods","odt","oga","ogg","ogv","opus","pdf","png","ppt","pptx","psd",
"raf", "rm","svg","tga","tif","tiff", "ts", "vob","wav","webm","webp","wma","wmv","xls","xlsx"
```
**Entry count: 62** (machine-recounted in Phase 1.5 from the array literal, all distinct, no `xcf`;
the earlier draft of this document said 58 — that was wrong and the corrected figure is load-bearing:
`documentation/development/AGENTS.md` § 2.1 requires "61+ input extensions", and the Go `domain.CompatibleInputExtensions` table
must contain exactly these 62 strings in exactly this order). Consumed by the Settings UI
(`ViewModels/SettingsViewModel.cs` `InitializeCompatibleInputExtensions`, `Helpers.cs:390` region) and
by the extension-matrix validation, **not** by the conversion engine itself — the engine only ever
calls `GetExtensionCategory` (§ 1.4) and `IsOutputTypeCompatibleWithCategory` (§ 1.6).

### 1.6 `Helpers.IsOutputTypeCompatibleWithCategory(outputType, category)` — exact truth (`Helpers.cs:192-232`)

This is the **only** compatibility function in the codebase; no `IsInputExtensionCompatibleWithOutputType` exists. Pre-rule:

- If `category == "Misc"` → **return true for every OutputType including `None`**
  (`Helpers.cs:194-198`, comment: “Misc category contains unsorted input extensions, so we consider
  that they are compatible to be tolerant”).

Then (`Helpers.cs:200-231`), compatible ⇔ category is in the listed set:

| OutputType | Lines | Compatible categories |
|---|---|---|
| `Aac` | 202-207 | Audio, Video |
| `Flac` | 202-207 | Audio, Video |
| `Mp3` | 202-207 | Audio, Video |
| `Ogg` | 202-207 | Audio, Video |
| `Wav` | 202-207 | Audio, Video |
| `Avi` | 209-214 | Video, Animated Image |
| `Mkv` | 209-214 | Video, Animated Image |
| `Mp4` | 209-214 | Video, Animated Image |
| `Ogv` | 209-214 | Video, Animated Image |
| `Webm` | 209-214 | Video, Animated Image |
| `Avif` | 216-221 | Image, Document, Animated Image |
| `Ico` | 216-221 | Image, Document, Animated Image |
| `Jpg` | 216-221 | Image, Document, Animated Image |
| `Png` | 216-221 | Image, Document, Animated Image |
| `Webp` | 216-221 | Image, Document, Animated Image |
| `Gif` | 223-224 | Image, Video, Animated Image |
| `Pdf` | 226-227 | Image, Document |
| anything else (`None`, or unknown enum value) | 229-230 | false (default arm) |

Call sites:
1. `ConversionJob.PrepareConversion` (`ConversionJobs/ConversionJob.cs:223-230`) — runtime gate;
   failure → `ConversionFailed(Properties.Resources.ErrorInputTypeIncompatibleWithOutputType)`
   (message: `The input file type is not compatible with the selected output file type.`, `Properties/Resources.resx:475-476`).
2. `ConversionPreset.CoerceInputTypes` (`ConversionPreset.cs:392-409`) — silently removes
   incompatible InputTypes from a preset whenever `OutputType` is set.
3. Settings UI tree (`ViewModels/SettingsViewModel.cs:112`).

### 1.7 `ConversionJobFactory.Create(preset, inputFilePath)` — decision tree in SOURCE ORDER (`ConversionJobs/ConversionJobFactory.cs:7-55`)

Extension is taken first: `Path.GetExtension` → `ToLowerInvariant()` → strip dot
(`ConversionJobFactory.cs:9-10`). The checks are `if`s, **not** a switch on OutputType — hence input
extension always beats the output type.

Order (first match wins):

| # | Condition (verbatim) | Job created | Lines |
|---|---|---|---|
| 1 | `inputFileExtension == "cda"` | `ConversionJob_ExtractCDA` | 11-14 |
| 2 | `inputFileExtension == "docx" \|\| == "odt" \|\| == "doc"` | `ConversionJob_Word` | 16-19 |
| 3 | `inputFileExtension == "xlsx" \|\| == "ods" \|\| == "xls"` | `ConversionJob_Excel` | 21-24 |
| 4 | `inputFileExtension == "pptx" \|\| == "odp" \|\| == "ppt"` | `ConversionJob_PowerPoint` | 26-29 |
| 5 | `preset.OutputType == OutputType.Ico` | `ConversionJob_Ico` | 31-34 |
| 6 | `preset.OutputType == OutputType.Gif` | `ConversionJob_Gif` | 36-39 |
| 7 | `preset.OutputType == OutputType.Pdf` | `ConversionJob_ImageMagick` | 41-44 |
| 8 | `preset.OutputType == Avif \|\| Jpg \|\| Png \|\| Webp` | `ConversionJob_ImageMagick` | 46-52 |
| 9 | (fallthrough) | `ConversionJob_FFMPEG` | 54 |

Consequences the Go port must reproduce:

- **xlsx → png** (the same holds for every Office input combined with any image output): rule 3
  wins → `ConversionJob_Excel`
  with `OutputType.Png`; the job exports the workbook to a **temporary PDF**, then chains a
  `ConversionPreset("Pdf to image", sourcePreset, "pdf")` through `ConversionJobFactory.Create` —
  the chained call re-enters the tree, `pdf` is not an Office extension, so rule 8 sends it to
  `ConversionJob_ImageMagick` (multi-page pdf → one png per page). (Section 4.4.)
- **doc → gif**: rule 2 → `ConversionJob_Word`; later `PrepareConversion` fails compatibility
  (Document vs Gif set) with `ErrorInputTypeIncompatibleWithOutputType`. Office→gif is impossible
  by design.
- **pdf → png/jpg/webp/avif**: rule 8 → ImageMagick with `isInputFilePdf == true` (multi-page path).
- **pdf → pdf**: rule 7 → ImageMagick; `ConvertPdf` reads pages and writes each page as a separate
  PDF (`OutputFilesCount = page count`).
- **cda → any**: rule 1 → `ConversionJob_ExtractCDA`; compatibility then applies (cda is Audio:
  Aac/Flac/Mp3/Ogg/Wav pass the gate; Avi/Mkv/Mp4/Ogv/Webm, Gif, Ico, Jpg, Png, Webp, Avif and Pdf
  all fail it, because those output types do not accept the Audio category).
- **Any input + OutputType.None**: rules 1-4 can still select Office jobs (extension beats type);
  otherwise falls to rule 9 → `ConversionJob_FFMPEG.FillFFMPEGArgumentsList` default arm throws
  `NotImplementedException` (`ConversionJob_FFMPEG.cs:409-411`) at `PrepareConversion` →
  `ErrorDuringJobInitialization`. Presets are never supposed to have `None`.
- **Ico/Gif output with Office input**: rules 2-4 beat rules 5-6 (e.g. `doc → ico` goes to Word;
  the chained “Pdf to image” preset still has `OutputType.Ico`, and the chained factory call is made
  from Word's `Initialize` with input extension `pdf`, so rule 5 (`Ico`) then wins for the chain —
  see §4.4; the chained job is `ConversionJob_Ico`, whose own intermediate is a PNG).

Known quirks (preserve or consciously fix):
- **Q1**: `Substring(1, inputFileExtension.Length - 1)` (`ConversionJobFactory.cs:10`) throws
  `ArgumentOutOfRangeException` for a file without any extension (GetExtension returns `""`).
- **Q2**: `ConversionJob.PrepareConversion` strips the dot but **never lowercases** the extension
  before `GetExtensionCategory` (`ConversionJob.cs:223-225`); an uppercase `.MP4` input is
  categorized `Misc`, which makes everything compatible (tolerant fall-through).
- **Q3**: Factory comparison of `OutputType` (rules 5-8) uses the preset, i.e. it ignores
  `InputTypes` entirely — the per-preset input-type list is only advisory (UI/coercion).

---

## 2. PRESET SETTINGS SCHEMA & PER-OUTPUTTYPE DEFAULTS

### 2.1 `ConversionPreset` shape (`ConversionPreset/ConversionPreset.cs`)

- XML: `[XmlRoot][XmlType]`; attributes `Name` (= `FullName`, folded into
  `ParentFoldersNames[]/ShortName`, `ConversionPreset.cs:68-102`), `OutputType` (enum name),
  elements `InputTypes` (lowercased on set, `ConversionPreset.cs:144-162`),
  `InputPostConversionAction` (164-177), `Settings` (repeated
  `<Settings Key="X" Value="Y"/>` elements, serialized from the flat `Dictionary<string,string>`, `ConversionPreset.cs:179-221` +
  `ConversionSetting` struct `580-601`), `OutputFileNameTemplate` (223-236).
- `OutputType` **setter** (123-135) runs, in order: assign → `InitializeDefaultSettings(outputType)`
  (clears the settings dictionary and re-seeds per-type defaults) → `OnPropertyChanged` →
  `CoerceInputTypes()` (drops input types incompatible with the new output type).
- Constructors:
  - parameterless (26-29): `FullName = Properties.Resources.DefaultPresetName` (“New preset”,
    `Properties/Resources.resx:433-435`); `outputFileNameTemplate` stays `null`.
  - `(shortName, outputType, params inputTypes)` (31-40): sets `OutputFileNameTemplate = "(p)(f)"`
    (line 39). Used by chained jobs (`"To compatible image"` presets).
  - `(shortName, source, params additionalInputTypes)` (42-66): copies parent folder names,
    output type (property set → defaults seeded), all source input types plus the additions,
    `OutputFileNameTemplate`, and every key/value via `SetSettingsValue` (irrelevant keys dropped).
    Used by Office chained presets (`"Pdf to image"`).
- Legacy aliases during XML load (`XmlSerializableSettings` setter, `ConversionPreset.cs:200-215`):
  - key `"Bitrate"` → stored under `AudioBitrate` (202-206)
  - key `"Encoding"` → stored under `AudioEncodingMode` (208-212)
- `Settings` property setter (247-273): merges a foreign `IConversionSettings` into the dictionary
  (add if missing, else overwrite) — no relevance filtering here.
- `ConversionSettings` (`ConversionPreset/ConversionSettings.cs:7-9`): plain
  `Dictionary<string,string> : IConversionSettings`. `IConversionSettings`
  (`ConversionPreset/IConversionSettings.cs:7-9`) = `IReadOnlyDictionary<string,string>`.
- `ConversionSettingsOverride` (`ConversionPreset/ConversionSettingsOverride.cs:8-77`): read-only
  single key/value `IConversionSettings` struct used by the UI converter
  `ValueConverters/ConversionSettingsToString.cs:73`; indexer throws `KeyNotFoundException` for the
  other key (37-48). It is **not** a preset-override merge mechanism at conversion time.

### 2.2 Accessors and relevance logic

- `SetSettingsValue(key, value)` (327-352): null/empty key → `ArgumentNullException` (329-332);
  null value → `ArgumentNullException` (334-337); **key not in the seeded dictionary → silently
  ignored** (339-342); otherwise add-or-overwrite.
- `GetSettingsValue(key)` (354-367): returns raw string or `null`.
- `GetSettingsValue<T>(key)` (369-385): `null` → `default(T)` (so missing bool = `false`, missing
  int = `0`, missing float = `0f`); enum `T` → `Enum.Parse(type, value)` (**case-sensitive**);
  otherwise `Convert.ChangeType(value, typeof(T), NumberFormatInfo.InvariantInfo)` — invariant
  culture, so `1.5` parses with a dot.
- `IsRelevantSetting(key)` (387-390): `Settings.ContainsKey(key)`. “Relevant” therefore equals
  “seeded by `InitializeDefaultSettings` for this output type”. `Clean()` (275-291) prunes keys that
  became irrelevant after an output-type change. ImageMagick guards every transform with
  `IsRelevantSetting` (`ConversionJob_ImageMagick.cs:162,173,186,204`), which is why e.g. an
  image→pdf preset performs no scaling (Pdf seeds **no** keys, see table).
- `InitializeSettingsValue(key, value, force=false)` (558-578): add-if-missing; overwrite only when
  `force` is true (used for the two `AudioEncodingMode` seeds with `force: true`).
- Default throw: `InitializeDefaultSettings` ends with `default: throw new System.Exception("Missing default settings for type " + outputType)` (551-552), so seeding with `OutputType.None` is fatal.

### 2.3 `ConversionSettingKeys` — every constant verbatim (`ConversionPreset.cs:603-623`)

| Constant | Exact string value | Line | Seeded for (see 2.4) | Read by |
|---|---|---|---|---|
| `AudioEncodingMode` | `"AudioEncodingMode"` | 605 | Mp3, Wav | `ConversionJob_FFMPEG.cs:231,365` |
| `AudioBitrate` | `"AudioBitrate"` | 606 | Aac, Ogg, Mp3, Avi, Mkv, Mp4, Ogv, Webm | `ConversionJob_FFMPEG.cs:118,132,232,261,309,322,378` |
| `AudioChannelCount` | `"AudioChannelCount"` | 607 | Aac, Flac, Ogg, Mp3, Wav | `ConversionJob_FFMPEG.Converters.cs:31` |
| `ImageQuality` | `"ImageQuality"` | 608 | Avif, Jpg, Webp | `ConversionJob_FFMPEG.cs:208`; `ConversionJob_ImageMagick.cs:222,231,240` |
| `ImageScale` | `"ImageScale"` | 609 | Avif, Png, Jpg, Webp | `ConversionJob_FFMPEG.cs:210,344`; `ConversionJob_ImageMagick.cs:117,164` |
| `ImageRotation` | `"ImageRotation"` | 610 | Avif, Png, Jpg, Webp | `ConversionJob_ImageMagick.cs:175` |
| `ImageClampSizePowerOf2` | `"ImageClampSizePowerOf2"` | 611 | Avif, Png, Jpg, Webp (+ Ico chain via set) | `ConversionJob_ImageMagick.cs:188` |
| `ImageMaximumSize` | `"ImageMaximumSize"` | 612 | Avif, Png, Jpg, Webp (+ Ico chain via set) | `ConversionJob_ImageMagick.cs:206` |
| `VideoQuality` | `"VideoQuality"` | 613 | Avi, Mkv, Mp4, Ogv, Webm | `ConversionJob_FFMPEG.cs:131,259,321,377` |
| `VideoEncodingSpeed` | `"VideoEncodingSpeed"` | 614 | Mkv, Mp4 | `ConversionJob_FFMPEG.cs:260` |
| `VideoScale` | `"VideoScale"` | 615 | Avi, Mkv, Mp4, Ogv, Webm, Gif | `ConversionJob_FFMPEG.Converters.cs:42` |
| `VideoRotation` | `"VideoRotation"` | 616 | Avi, Mkv, Mp4, Ogv, Webm, Gif | `ConversionJob_FFMPEG.Converters.cs:63` |
| `VideoFramesPerSecond` | `"VideoFramesPerSecond"` | 617 | Gif | `ConversionJob_FFMPEG.cs:175` |
| `FFMPEGCustomCommand` | `"FFMPEGCustomCommand"` | 618 | all FFMPEG types (Aac, Flac, Ogg, Mp3, Wav, Avi, Mkv, Mp4, Ogv, Webm) | `ConversionJob_FFMPEG.cs:97` |
| `EnableAudio` | `"EnableAudio"` | 620 | Avi, Mkv, Mp4, Ogv, Webm | `ConversionJob_FFMPEG.cs:137,269,328,395` |
| `EnableVideo` | `"EnableVideo"` | 621 | **never seeded, never read** (dead constant; grep finds no other use) | — |
| `EnableFFMPEGCustomCommand` | `"EnableFFMPEGCustomCommand"` | 622 | Aac, Flac, Ogg, Mp3, Wav, Avi, Mkv, Mp4, Ogv, Webm | `ConversionJob_FFMPEG.cs:93` |

### 2.4 `InitializeDefaultSettings(outputType)` — exact defaults for EVERY OutputType (`ConversionPreset.cs:411-556`)

Values are stored as **strings**. `force` column = the `force: true` parameter on
`InitializeSettingsValue`.

| # | OutputType | Key | Default value | force | Lines |
|---|---|---|---|---|---|
| 1 | Aac | AudioBitrate | `"128"` | false | 419 |
| 2 | Aac | AudioChannelCount | `"0"` | false | 420 |
| 3 | Aac | EnableFFMPEGCustomCommand | `"False"` | false | 421 |
| 4 | Aac | FFMPEGCustomCommand | `""` (empty) | false | 422 |
| 5 | Flac | AudioChannelCount | `"0"` | false | 426 |
| 6 | Flac | EnableFFMPEGCustomCommand | `"False"` | false | 427 |
| 7 | Flac | FFMPEGCustomCommand | `""` | false | 428 |
| 8 | Ogg | AudioBitrate | `"160"` | false | 432 |
| 9 | Ogg | AudioChannelCount | `"0"` | false | 433 |
| 10 | Ogg | EnableFFMPEGCustomCommand | `"False"` | false | 434 |
| 11 | Ogg | FFMPEGCustomCommand | `""` | false | 435 |
| 12 | Mp3 | AudioEncodingMode | `"Mp3VBR"` (`EncodingMode.Mp3VBR.ToString()`) | **true** | 439 |
| 13 | Mp3 | AudioBitrate | `"190"` | false | 440 |
| 14 | Mp3 | AudioChannelCount | `"0"` | false | 441 |
| 15 | Mp3 | EnableFFMPEGCustomCommand | `"False"` | false | 442 |
| 16 | Mp3 | FFMPEGCustomCommand | `""` | false | 443 |
| 17 | Wav | AudioEncodingMode | `"Wav16"` | **true** | 447 |
| 18 | Wav | AudioChannelCount | `"0"` | false | 448 |
| 19 | Wav | EnableFFMPEGCustomCommand | `"False"` | false | 449 |
| 20 | Wav | FFMPEGCustomCommand | `""` | false | 450 |
| 21 | Avi | EnableAudio | `"True"` | false | 455 |
| 22 | Avi | VideoQuality | `"20"` | false | 456 |
| 23 | Avi | VideoScale | `"1"` | false | 457 |
| 24 | Avi | VideoRotation | `"0"` | false | 458 |
| 25 | Avi | AudioBitrate | `"190"` | false | 459 |
| 26 | Avi | EnableFFMPEGCustomCommand | `"False"` | false | 460 |
| 27 | Avi | FFMPEGCustomCommand | `""` | false | 461 |
| 28 | Mkv | EnableAudio | `"True"` | false | 465 |
| 29 | Mkv | VideoQuality | `"28"` | false | 466 |
| 30 | Mkv | VideoEncodingSpeed | `"Medium"` | false | 467 |
| 31 | Mkv | VideoScale | `"1"` | false | 468 |
| 32 | Mkv | VideoRotation | `"0"` | false | 469 |
| 33 | Mkv | AudioBitrate | `"128"` | false | 470 |
| 34 | Mkv | EnableFFMPEGCustomCommand | `"False"` | false | 471 |
| 35 | Mkv | FFMPEGCustomCommand | `""` | false | 472 |
| 36 | Mp4 | EnableAudio | `"True"` | false | 476 |
| 37 | Mp4 | VideoQuality | `"28"` | false | 477 |
| 38 | Mp4 | VideoEncodingSpeed | `"Medium"` | false | 478 |
| 39 | Mp4 | VideoScale | `"1"` | false | 479 |
| 40 | Mp4 | VideoRotation | `"0"` | false | 480 |
| 41 | Mp4 | AudioBitrate | `"128"` | false | 481 |
| 42 | Mp4 | EnableFFMPEGCustomCommand | `"False"` | false | 482 |
| 43 | Mp4 | FFMPEGCustomCommand | `""` | false | 483 |
| 44 | Ogv | EnableAudio | `"True"` | false | 487 |
| 45 | Ogv | VideoQuality | `"7"` | false | 488 |
| 46 | Ogv | VideoScale | `"1"` | false | 489 |
| 47 | Ogv | VideoRotation | `"0"` | false | 490 |
| 48 | Ogv | AudioBitrate | `"160"` | false | 491 |
| 49 | Ogv | EnableFFMPEGCustomCommand | `"False"` | false | 492 |
| 50 | Ogv | FFMPEGCustomCommand | `""` | false | 493 |
| 51 | Webm | EnableAudio | `"True"` | false | 497 |
| 52 | Webm | AudioBitrate | `"160"` | false | 498 |
| 53 | Webm | VideoQuality | `"40"` | false | 499 |
| 54 | Webm | VideoScale | `"1"` | false | 500 |
| 55 | Webm | VideoRotation | `"0"` | false | 501 |
| 56 | Webm | EnableFFMPEGCustomCommand | `"False"` | false | 502 |
| 57 | Webm | FFMPEGCustomCommand | `""` | false | 503 |
| 58 | Avif | ImageQuality | `"50"` | false | 508 |
| 59 | Avif | ImageScale | `"1"` | false | 509 |
| 60 | Avif | ImageRotation | `"0"` | false | 510 |
| 61 | Avif | ImageClampSizePowerOf2 | `"False"` | false | 511 |
| 62 | Avif | ImageMaximumSize | `"0"` | false | 512 |
| 63 | Gif | VideoScale | `"1"` | false | 516 |
| 64 | Gif | VideoRotation | `"0"` | false | 517 |
| 65 | Gif | VideoFramesPerSecond | `"15"` | false | 518 |
| 66 | Png | ImageScale | `"1"` | false | 522 |
| 67 | Png | ImageRotation | `"0"` | false | 523 |
| 68 | Png | ImageClampSizePowerOf2 | `"False"` | false | 524 |
| 69 | Png | ImageMaximumSize | `"0"` | false | 525 |
| 70 | Jpg | ImageQuality | `"90"` | false | 529 |
| 71 | Jpg | ImageScale | `"1"` | false | 530 |
| 72 | Jpg | ImageRotation | `"0"` | false | 531 |
| 73 | Jpg | ImageClampSizePowerOf2 | `"False"` | false | 532 |
| 74 | Jpg | ImageMaximumSize | `"0"` | false | 533 |
| 75 | Webp | ImageQuality | `"40"` | false | 537 |
| 76 | Webp | ImageScale | `"1"` | false | 538 |
| 77 | Webp | ImageRotation | `"0"` | false | 539 |
| 78 | Webp | ImageClampSizePowerOf2 | `"False"` | false | 540 |
| 79 | Webp | ImageMaximumSize | `"0"` | false | 541 |
| 80 | Ico | *(no keys — empty case body)* | — | — | 544-545 |
| 81 | Pdf | *(no keys — empty case body)* | — | — | 548-549 |
| — | None / unknown | `throw new Exception("Missing default settings for type " + outputType)` | — | — | 551-552 |

All 17 real types appear above; `Ico` and `Pdf` deliberately have **zero** settings.
`ConversionJob_Ico` later *adds* two keys to its chained PNG preset with
`SetSettingsValue` (`ConversionJob_Ico.cs:42-43`). Relevance filtering in `SetSettingsValue` does
not reject them here, because the chained preset constructed by
`new ConversionPreset("To compatible image", OutputType.Png, ConversionPreset.InputTypes.ToArray())`
seeds ImageClampSizePowerOf2 and ImageMaximumSize (rows 68-69), so the two
`SetSettingsValue` calls are relevant and do flip them to `"True"` / `"256"`.

Reference: the shipped `Settings.default.xml` (copied next to the exe, `FileConverter.csproj:425`)
contains the factory presets with *different tuned values* (e.g. “To Mp4” uses `VideoQuality=30`,
`AudioBitrate=155`; “To Mp4 (low quality)” `VideoQuality=20`, `AudioBitrate=96`; “To Ogv”
`VideoQuality=8`; `MaximumNumberOfSimultaneousConversions=2` at `Settings.default.xml:3`). These
override the C# defaults above only for the shipped presets, because XML `<Settings>` elements are
applied after `InitializeDefaultSettings` during deserialization.

### 2.5 `OutputFileNameTemplate` ↔ `GenerateOutputFilePath` interaction

- Field default `"(p)(f)"` for code-constructed presets (`ConversionPreset.cs:39`); XML presets carry
  an explicit `<OutputFileNameTemplate>` element (223-236); the WPF-default parameterless ctor has
  `null` template → empty template branch in the token engine (`PathHelpers.cs:153-157`) emits the
  plain “same path, new extension” rule.
- The engine calls it exactly once per output slot:
  `ConversionJob.PrepareConversion` → `this.ConversionPreset.GenerateOutputFilePath(initialInputPath, index + 1, OutputFilePaths.Length)`
  (`ConversionJob.cs:247`), which is a thin wrapper over
  `PathHelpers.GenerateFilePathFromTemplate(inputFilePath, OutputType, template, numberIndex, numberMax)`
  (`ConversionPreset.cs:322-325`). `(n:i)` = 1-based page/track number, `(n:c)` = total count
  (`PathHelpers.cs:208-209`). **Token semantics: docs/02.**
- Output files are then passed through `PathHelpers.IsPathValid` → `CreateFolders` →
  `GenerateUniquePath(path, alreadyAssignedOutputs)` (`ConversionJob.cs:249-288`), see Section 5.

### 2.6 Auxiliary enums used as setting values

`EncodingMode` (`Application/FileConverter/Controls/EncodingMode.cs:5-18`) — serialized as name in
`AudioEncodingMode`:

| Value | Line | Used by |
|---|---|---|
| `Wav8` | 7 | Wav output |
| `Wav16` | 8 | Wav output (default) |
| `Wav24` | 9 | Wav output |
| `Wav32` | 10 | Wav output |
| `Mp3VBR` | 12 | Mp3 output (default) |
| `Mp3CBR` | 13 | Mp3 output |
| `OggVBR` | 15 | (UI mode tag only; Ogg pipeline has no mode switch) |
| `AacVBR` | 17 | (UI mode tag only; AAC pipeline has no mode switch) |

`VideoEncodingSpeed` (`ConversionJobs/VideoEncodingSpeed.cs:5-16`), stored as name in
`VideoEncodingSpeed` (Mkv/Mp4): `UltraFast`(7) `SuperFast`(8) `VeryFast`(9) `Faster`(10) `Fast`(11)
`Medium`(12) `Slow`(13) `Slower`(14) `VerySlow`(15) — 9 values; ffmpeg mapping in §3.5.

`Helpers.HardwareAccelerationMode` (`Helpers.cs:355-360`): `Off`(357) `CUDA`(358) `AMF`(359) —
global application setting `Settings.HardwareAccelerationMode` (`Settings.cs:25,226-239`, default
`Off`), read in the Mp4/Mkv pipeline (`ConversionJob_FFMPEG.cs:263`).

**Valid bitrate domains** (enforced by the UI slider `Controls/EncodingQualitySliderControl.xaml.cs`):

| Mode | Min | Max | Tick values (kbit/s) | Lines |
|---|---|---|---|---|
| `Mp3VBR` | 65 | 245 | 65, 85, 100, 115, 130, 165, 175, 190, 225, 245 | 79-97 |
| `Mp3CBR` | 8 | 320 | 8, 16, 24, 32, 40, 48, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320 | 99-123 |
| `OggVBR` | 32 | 500 | 32, 48, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 500 | 125-146 |
| `AacVBR` | 16 | 460 | 16, 32, 48, 64, 80, 96, 112, 128, 155, 192, 224, 256, 340, 460 | 148-170 |

The tick lists are identical to the switch-cases of the FFMPEG bitrate converters (§3.5), so a
value outside them throws at conversion time (`Unknown VBR bitrate.` for MP3/AAC,
`Unknown Ogg VBR bitrate.` for Vorbis) even though the engine has no
own validation. `GetNearestTickValue` (186-202) snaps any externally supplied value to the nearest
tick before storing.

---

## 3. EXACT FFMPEG PIPELINES

Class: `ConversionJob_FFMPEG : ConversionJob` (partial: `ConversionJobs/ConversionJob_FFMPEG.cs` +
`ConversionJobs/ConversionJob_FFMPEG.Converters.cs`). Subclassing surface used by the engine:
`FfmpegPath` is `protected virtual` (overridable in Go by a path-provider function) and nothing else
is overridden anywhere (grep confirms single definition of `FillFFMpegArgumentsList`).

### 3.1 Process launch setup (`ConversionJob_FFMPEG.cs:59-87`)

1. `Initialize()` guards null preset (throws `Exception("The conversion preset must be valid.")`,
   63-66).
2. `FfmpegPath` (50-57): `Path.GetDirectoryName(Assembly.GetExecutingAssembly().Location)` combined
   with the literal `"ffmpeg.exe"`.
3. If `!File.Exists(ffmpegPath)` → `ConversionFailed(Properties.Resources.ErrorCantFindFFMPEG)`
   (message verbatim: `Fail to find ffmpeg executable. You should try to reinstall the
   application.`, `Properties/Resources.resx:445-446`), log
   `Can't find ffmpeg executable ({ffmpegPath}). Try to reinstall the application.`, return (70-76).
4. `ProcessStartInfo(ffmpegPath)` with `CreateNoWindow = true`, `UseShellExecute = false`,
   `RedirectStandardOutput = true`, `RedirectStandardError = true` (78-84).
5. `FillFFMpegArgumentsList()` builds the pass list (86).

Base argument prefix used by **every** pass template (verbatim):

```
const string baseArgs = "-n -progress pipe:1";   // ConversionJob_FFMPEG.cs:91
```

`-n` = never overwrite (ffmpeg refuses to clobber; output paths were already made unique by
`PrepareConversion`). `-progress pipe:1` sends machine-readable progress to stdout — but the reader
loop consumes **stderr** only (§3.3); stdout is redirected and never read. In the Go port, either
discard stdout or parse `key=value` progress from it deliberately; the legacy behavior is:
stderr drives everything.

Two metadata flag constants (105-109):

```
const string MP3MetadataArgs = "-id3v2_version 3 -write_id3v1 1";   // line 106
const string AACMetadataArgs = "-write_apetag 1";                   // line 109
```

### 3.2 Multi-pass model (`FFMpegPass`)

Struct (`ConversionJob_FFMPEG.cs:545-564`):

| Field | Meaning | Default from 1-arg ctor |
|---|---|---|
| `Name` | shown as `UserState` while running | `"Conversion"` (560) |
| `Arguments` | full CLI argument line for one process launch | — |
| `FileToDelete` | intermediate file removed after **all** passes | `""` (562) |

List: `ffmpegArgumentStringByPass` (line 25). Validation after building (414-425): empty list →
`Exception("No ffmpeg arguments generated.")`; any pass with empty `Arguments` →
`Exception("Invalid ffmpeg process arguments.")` — both surface as `ErrorDuringJobInitialization`
through `PrepareConversion`. Only Gif uses 2 passes (`"Indexing colors"` first, default name
`"Conversion"` second); everything else 1 pass.

### 3.3 Execution loop (`ConversionJob_FFMPEG.cs:428-492`)

For each pass in order: set `UserState = pass.Name`; set `Arguments`; log
`Execute command: {FileName} {Arguments}.`; then:

- `Process.Start(startInfo)` inside try/catch; on launch failure →
  `ConversionFailed(Properties.Resources.ErrorFailedToLaunchFFMPEG)`
  (`Fail to launch ffmpeg.`, `Resources.resx:454-455`) + rethrow (469-473).
- Read **StandardError** line by line until EOF: each iteration, if
  `CancelIsRequested && !exeProcess.HasExited` → `exeProcess.Kill()` (453-456);
  every line goes to `ParseFFMPEGOutput(line)` and to the debug log as `ffmpeg output: {result}`
  (458-462).
- `WaitForExit()` (466). No exit-code inspection exists in the legacy job (a killed process simply
  ends the pass; the cancel path already set Failed).

After all passes (478-491): for every pass with non-empty `FileToDelete` → log
`Delete intermediate file {path}.` then `File.Delete(FileToDelete)` — for Gif this is the palette PNG.
Note: deletion is unconditional even if a pass failed earlier and the exception propagated.

### 3.4 Progress parsing — verbatim regexes & math (`ConversionJob_FFMPEG.cs:17-18, 494-543`)

```csharp
new Regex(@"Duration:\s*([0-9][0-9]):([0-9][0-9]):([0-9][0-9])\.([0-9][0-9]),.*bitrate:\s*([0-9]+) kb\/s")      // line 17
new Regex(@"size=\s*([0-9]+).*time=([0-9][0-9]):([0-9][0-9]):([0-9][0-9]).([0-9][0-9])\s+bitrate=\s*([0-9]+.[0-9])") // line 18
```

`ParseFFMPEGOutput(input)` logic:

1. Duration match (≥6 groups): `fileDuration = TimeSpan(0, HH, MM, SS, cc*10)` (centiseconds →
   milliseconds ×10); group 5 bitrate parsed and unused (496-506). Note the regex requires a
   trailing `bitrate:` digits ` kb/s` tail after the comma, so a Duration line lacking the bitrate
   part never initializes `fileDuration`.
2. Progress match **only if `fileDuration.Ticks > 0`** (508): the line is then matched against
   `progressRegex` and requires **`match.Groups.Count >= 7`** (511) before any math runs; parse
   `actualConvertedDuration = TimeSpan(0, HH, MM, SS, cc*10)`; then the progress math per pass:
   `Progress = actualConvertedDuration.Ticks / (float)fileDuration.Ticks` (513-525). Group 1 (size)
   and group 6 (bitrate float) are parsed but unused. Note the time group separator in
   `progressRegex` (quoted in full at § 3.4 above: `size=\s*([0-9]+).*time=([0-9][0-9]):([0-9][0-9]):([0-9][0-9]).([0-9][0-9])\s+bitrate=\s*([0-9]+.[0-9])`)
   is an unescaped `.` between the seconds and centiseconds groups at line 18, so it matches any
   single character there — reproduce the regex literally rather than "fixing" it. Each pass
   re-initializes duration from its own stderr, so per-pass progress is
   independently 0→1; the Gif UI shows the 2 passes sequentially (each pass restarts from 0).
3. Failure sniffing (528-542): strip both `InputFilePath` and `OutputFilePath` substrings from the
   line first (avoids false positives from file names, GitHub issue #247). If the remainder contains
   `"Exiting."`, `"Error"`, `"Unsupported dimensions"`, or `"No such file or directory"` →
   **unless** it starts with `"Error while decoding stream"` **and** ends with
   `"Invalid data found when processing input"` (allowed broken-first-frame transport streams,
   trac ticket 1622) → `ConversionFailed(rawLine)`.

### 3.5 Every math converter — verbatim (`ConversionJobs/ConversionJob_FFMPEG.Converters.cs`)

`Encapsulate(optionName, args)` (12-20): empty args → `""`, else `{optionName} "{args}"`
(used for `-vf` groups; the Gif/Jpg/Png cases embed filters without it).

`ComputeAudioChannelArgs(preset)` (28-38): `AudioChannelCount > 0` → `-ac {n}`, else `""`.
(0 or negative = keep input channels.)

`ComputeTransformArgs(preset, hwAccel = Off)` (40-118) — builds the `-vf` value for video outputs:

Scale part (`scaleFactor = VideoScale` float):
- If `OutputType ∈ {Mkv, Mp4}` (h264 → dimensions must be divisible by 2; **applied even when
  scaleFactor == 1**):
  - `hwAccel == CUDA`: `scale_cuda=trunc(iw*{f}/2)*2:trunc(ih*{f}/2)*2:format=yuv420p` (51)
  - otherwise: `scale=trunc(iw*{f}/2)*2:trunc(ih*{f}/2)*2` (54)
  - `{f}` = `scaleFactor.ToString("#.##", InvariantCulture)` (one or two decimals, trailing zeros
    trimmed)
- Else if `|scaleFactor − 1| ≥ 0.005f`: `scale=iw*{f}:ih*{f}` (58-60)
- Else: no scale segment.

Rotation part (`rotationAngleInDegrees = VideoRotation` float), gated on `|angle − 0| ≥ 0.05f` (65):

| Rotation angle (°) | Tolerance | Emitted filter | Line | Meaning (source comment 67-71: 0 = 90° CCW + vertical flip, 1 = 90° CW, 2 = 90° CCW, 3 = 90° CW + vertical flip) |
|---|---|---|---|---|
| 90 (±0.05) | `|angle−90| ≤ 0.05f` | `transpose=2` | 72-74 | 90° **counter-clockwise** |
| 180 (±0.05) | `|angle−180| ≤ 0.05f` | `vflip,hflip` | 76-78 | 180° |
| 270 (±0.05) | `|angle−270| ≤ 0.05f` | `transpose=1` | 80-82 | 90° clockwise |
| any other angle | — | nothing; `Diagnostics.Debug.LogError($"Unsupported rotation: {angle}°")` | 84-87 | conversion continues unrotated |

Assembly (91-105): `scale` segment, then `,` separator, then rotation segment if both non-empty.
Final touch (107-115): if `hwAccel != CUDA` **and** `OutputType ∈ {Mkv, Mp4}`, append
`format=yuv420p` (comma only when a segment already exists) for player compatibility; CUDA already
requested `format=yuv420p` inside `scale_cuda`. (A commented-out developer note about making this an
option exists at line 114; it is dead text, not behavior.)

Bitrate → quality lookups (all exact-key switches; unmatched key → exception thrown, no rounding):

`MP3VBRBitrateToQualityIndex(int)` (126-162) — `-q:a`/`-qscale:a` index for libmp3lame:

| bitrate | 245 | 225 | 190 | 175 | 165 | 130 | 115 | 100 | 85 | 65 |
|---|---|---|---|---|---|---|---|---|---|---|
| q index | 0 | 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8 | 9 |

else `throw new Exception("Unknown VBR bitrate.")` (161).

`OGGVBRBitrateToQualityIndex(int)` (170-215) — libvorbis `-qscale:a`. **Note:** the parent brief
called this function “OGGVorbisBitrateToQualityIndex”; the actual identifier is `OGGVBRBitrateToQualityIndex`.

| bitrate | 500 | 320 | 256 | 224 | 192 | 160 | 128 | 112 | 96 | 80 | 64 | 48 | 32 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| q index | 10 | 9 | 8 | 7 | 6 | 5 | 4 | 3 | 2 | 1 | 0 | −1 | −2 |

else `throw new Exception("Unknown Ogg VBR bitrate.")` (214).

`AACBitrateToQualityIndex(int) → string` (402-450) — `-q:a` / `-qscale:a` quality for native AAC
(“retro engineered”, see `Resources/FFMPEG retro engineering.ods`):

| bitrate | 460 | 340 | 256 | 224 | 192 | 155 | 128 | 112 | 96 | 80 | 64 | 48 | 32 | 16 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| q value | `3.9` | `3` | `2.2` | `1.9` | `1.6` | `1.3` | `1` | `0.9` | `0.75` | `0.6` | `0.45` | `0.3` | `0.2` | `0.1` |

else `throw new Exception("Unknown VBR bitrate.")` (449).

Pure formulas:

| Converter | Formula | Lines | Used where |
|---|---|---|---|
| `MPEG4QualityToQualityIndex(quality)` | `31 − quality` | 262-265 | Avi `-qscale:v` |
| `H264QualityToCRF(quality)` | `51 − quality` | 275-278 | Mkv/Mp4 `-crf`, NVENC `-qp`, AMF `-qp_i/-qp_p` |
| `JPGQualityToQualityIndex(quality)` | `31 − quality` | 287-290 | Jpg `-q:v` (ffmpeg path only) |
| `WebmQualityToCRF(quality)` | `63 − quality` | 459-462 | Webm `-crf` |
| `OGVTheoraQualityToQualityIndex(quality)` | identity `quality` (0-10 scale) | 224-227 | Ogv `-qscale:v` |

`WAVEncodingToCodecArgument(EncodingMode)` (235-253): `Wav8→"pcm_s8le"`, `Wav16→"pcm_s16le"`,
`Wav24→"pcm_s24le"`, `Wav32→"pcm_s32le"`; else `throw new Exception("Unknown Wav encoding.")` (252).

`H264EncodingSpeedToPreset(VideoEncodingSpeed)` (297-330) — libx264 `-preset`, all 9 values:

| Speed | preset | Speed | preset | Speed | preset |
|---|---|---|---|---|---|
| UltraFast | `ultrafast` | Medium | `medium` | Slow | `slow` |
| SuperFast | `superfast` | Fast | `fast` | Slower | `slower` |
| VeryFast | `veryfast` | Faster | `faster` | VerySlow | `veryslow` |

else `ArgumentOutOfRangeException(nameof(encodingSpeed), encodingSpeed,
"Unknown H264 encoding speed.")` (329).

`H264EncodingSpeedToNVENCPreset(speed)` (337-366) — h264_nvenc `-preset`:

| Speed | p |
|---|---|
| UltraFast | `p1` |
| SuperFast | `p2` |
| VeryFast | `p3` |
| Faster | `p4` |
| Fast | `p4` |
| Medium | `p4` |
| Slow | `p5` |
| Slower | `p6` |
| VerySlow | `p7` |

else `ArgumentOutOfRangeException` (365).

`H264EncodingSpeedToAMFQuality(speed)` (373-394) — h264_amf `-quality`:

| Speed | quality |
|---|---|
| UltraFast, SuperFast, VeryFast, Faster, Fast | `speed` |
| Medium, Slow | `balanced` |
| Slower, VerySlow | `quality` |

else `ArgumentOutOfRangeException` (393).

### 3.6 Full CLI argument templates per output type (`ConversionJob_FFMPEG.cs:89-426`)

Curly-brace placeholders in the templates below mark interpolation points; input path is always `"{InputFilePath}"` and final output
`"{OutputFilePath}"` (both quoted). Where the templates show a space next to an empty optional
segment, the legacy string had exactly that double space — harmless to ffmpeg, but byte-exact
command logging should keep it.

**Custom-command override (checked FIRST for every FFMPEG type, 93-103):**
`EnableFFMPEGCustomCommand` (bool) true → all other settings are ignored; a single pass is emitted:

```
-n -progress pipe:1 -i "{InputFilePath}" {customCommand} "{OutputFilePath}"
```

`customCommand = GetSettingsValue<string>(FFMPEGCustomCommand) ?? string.Empty` (97) — it is
**inserted verbatim** between `-i` and the output path; nothing merges or replaces standard args,
the custom string *replaces* the whole encoder-args segment. Error handling: since
`FFMPEGCustomCommand` seeds as `""`, a user enabling the flag without text runs ffmpeg with no codec
args; ffmpeg's own stderr decides (failure sniffing §3.4). Reachable types = every type seeded with
the two keys: Aac, Flac, Ogg, Mp3, Wav, Avi, Mkv, Mp4, Ogv, Webm (§2.4) — not Gif/Ico/Jpg/Png (they
have no custom-command keys), not Pdf/Avif (never FFMPEG).

| OutputType | Passes | Verbatim template | Lines |
|---|---|---|---|
| Aac | 1 | `-n -progress pipe:1 -i "{in}" -c:a aac -q:a {AACBitrateToQualityIndex(AudioBitrate)} {channelArgs} -write_apetag 1 "{out}"` | 113-126 |
| Avi | 1 | `-n -progress pipe:1 -i "{in}" -c:v mpeg4 -vtag xvid -qscale:v {31−VideoQuality} {audioArgs} {Encapsulate("-vf", transformArgs)} -id3v2_version 3 -write_id3v1 1 "{out}"` where audioArgs = `-an` if EnableAudio false, else `-c:a libmp3lame -qscale:a {MP3VBRBitrateToQualityIndex(AudioBitrate)}` | 128-150 |
| Flac | 1 | `-n -progress pipe:1 -i "{in}" -compression_level 12 {channelArgs} "{out}"` | 152-163 |
| Gif | 2 | pass 1 (Name `Indexing colors`, FileToDelete = palette): `-n -progress pipe:1 -i "{in}" -vf "{transformArgs},palettegen" "{palette}"` ; pass 2: `-n -progress pipe:1 -i "{in}" -i "{palette}" -lavfi "{transformArgs},paletteuse" "{out}"` where `transformArgs = ComputeTransformArgs(preset)` (scale/rotation, no yuv420p rule) and then `,fps={VideoFramesPerSecond}` is appended (comma added before fps only if transformArgs was non-empty, 176-181); `{palette}` = `PathHelpers.GenerateUniquePath(Path.GetTempPath() + Path.GetFileName(InputFilePath) + " - palette.png")` (168-170) — note the temp name embeds the *input* file name **with its extension** plus the suffix `" - palette.png"` | 165-194 |
| Ico | 1 | `-n -progress pipe:1 -i "{in}"  "{out}"` (encoderArgs = empty string; ffmpeg infers ICO muxing from the `.ico` output extension). Reached only via `ConversionJob_Ico` chain (§4.2) | 196-204 |
| Jpg | 1 | `-n -progress pipe:1 -i "{in}" -q:v {31−ImageQuality} {scaleArgs} "{out}"` where scaleArgs = `-vf scale=iw*{f}:ih*{f}` iff `|ImageScale−1| ≥ 0.005f` (`f` = `#.##` invariant), else empty. **Effectively dead**: the factory sends Jpg output to ImageMagick (§1.7 rule 8) | 206-224 |
| Mp3 | 1 | mode VBR (`EncodingMode.Mp3VBR`): `-n -progress pipe:1 -i "{in}" -codec:a libmp3lame -q:a {MP3VBRBitrateToQualityIndex(AudioBitrate)} {channelArgs} -id3v2_version 3 -write_id3v1 1 "{out}"` ; mode CBR: `-n -progress pipe:1 -i "{in}" -codec:a libmp3lame -b:a {AudioBitrate}k {channelArgs} -id3v2_version 3 -write_id3v1 1 "{out}"` ; other modes → empty encoderArgs (command still built with just base args; default mode is Mp3VBR) | 226-252 |
| Mkv & Mp4 (shared case) | 1 | see hardware table below | 254-303 |
| Ogg | 1 | `-n -progress pipe:1 -i "{in}" -vn -codec:a libvorbis -qscale:a {OGGVBRBitrateToQualityIndex(AudioBitrate)} {channelArgs} "{out}"` | 305-316 |
| Ogv | 1 | `-n -progress pipe:1 -i "{in}" -codec:v libtheora -qscale:v {VideoQuality} {audioArgs} {Encapsulate("-vf", transformArgs)} "{out}"` where audioArgs = `-an` if EnableAudio false, else `-codec:a libvorbis -qscale:a {OGGVBRBitrateToQualityIndex(AudioBitrate)}` | 318-340 |
| Png | 1 | `-n -progress pipe:1 -i "{in}" -compression_level 100 {scaleArgs} "{out}"` with same scaleArgs rule as Jpg. **Effectively dead** (factory → ImageMagick) | 342-359 |
| Wav | 1 | `-n -progress pipe:1 -i "{in}" -acodec {pcm_s8le\|pcm_s16le\|pcm_s24le\|pcm_s32le per AudioEncodingMode} {channelArgs} "{out}"` | 361-372 |
| Webm | 1 | `-n -progress pipe:1 -i "{in}" -c:v libvpx-vp9 {encodingArgs} {audioArgs} {Encapsulate("-vf", transformArgs)} "{out}"` where encodingArgs = `-lossless 1` iff `VideoQuality == 63` (max slider quality becomes lossless, 381-385), else `-crf {63−VideoQuality} -b:v 0`; audioArgs = `-an` if EnableAudio false, else `-c:a libvorbis -qscale:a {OGGVBRBitrateToQualityIndex(AudioBitrate)}` | 374-407 |
| Pdf, Avif, None, Gif-via-base | 0 | `default:` → `throw new NotImplementedException("Converter not implemented for output file type " + OutputType)`; Gif is handled but Pdf/Avif never reach this class through the factory | 409-411 |

Mkv/Mp4 detail (254-303). Inputs: `videoEncodingQuality = VideoQuality` int;
`videoEncodingSpeed = VideoEncodingSpeed` enum; `audioEncodingBitrate = AudioBitrate`;
`hwAccel = Settings.HardwareAccelerationMode` (global app setting, 263);
`transformArgs = ComputeTransformArgs(preset, hwAccel)`; `videoFilteringArgs =
Encapsulate("-vf", transformArgs)`; `audioArgs = -an` when EnableAudio false, else
`-c:a aac -qscale:a {AACBitrateToQualityIndex(AudioBitrate)}` (269-272).
Full line: `-n -progress pipe:1 {hwAccelArg} -i "{in}" -c:v {videoCodec} {videoCodecArgs} {audioArgs} {videoFilteringArgs} "{out}"` (296-298).

| hwAccel | `videoCodec` | `videoCodecArgs` | `hwAccelArg` (before `-i`) | Lines |
|---|---|---|---|---|
| Off (default) | `libx264` | `-preset {H264EncodingSpeedToPreset(speed)} -crf {51−VideoQuality}` | `""` | 274-276 |
| CUDA | `h264_nvenc` | `-preset {one of p1 through p7 per NVENC table} -rc constqp -qp {51−VideoQuality}` | `-hwaccel cuda -hwaccel_output_format cuda` | 280-286 |
| AMF | `h264_amf` | `-usage transcoding -quality {speed/balanced/quality} -qp_i {51−VideoQuality} -qp_p {51−VideoQuality} -qp_b {min(51, (51−VideoQuality)+2)}` | `""` (no hwaccel flags) | 288-293 |

`VideoEncodingSpeeds` static array (37-48) enumerates all nine speeds in enum order for UI binding;
not used by the pipeline itself.

---

## 4. EXACT IMAGEMAGICK / ICO / GIF / OFFICE / CDA PIPELINES

### 4.1 `ConversionJob_ImageMagick` (`ConversionJobs/ConversionJob_ImageMagick.cs`)

Constants (12-13): `BaseDpiForPdfConversion = 200f`; `PdfSuperSamplingRatio = 1` (an int `1`; the
supersampling downscale branch is compiled but unreachable — pragma-warned at 146-148).

`Initialize` (26-39): sets ghostscript dir to the application directory (30-31, §0.3);
`isInputFilePdf = Path.GetExtension(InputFilePath).ToLowerInvariant() == ".pdf"` (33).

`GetOutputFilesCount` (41-56): if input ends `.pdf` (case-insensitive): open
`MagickImageCollection` with `MagickReadSettings.Density = new Density(1, 1)` and return
`images.Count` (one output file per page). Otherwise 1. This drives `PrepareConversion`'s
per-slot path generation, so `(n:i)`/`(n:c)` tokens expand across pages (§2.5).

`Convert` (58-110): resets `CurrentOutputFilePathIndex = 0`; PDF input → `ConvertPdf()`; else
`pageCount = 1` and a single `MagickImage` load with format hints (76-102):

| Input ext (lowercased, with dot) | Hint | Line |
|---|---|---|
| `.avif` | `readSettings.Format = MagickFormat.Avif` (explicit format for proper reading) | 79-82 |
| `.cr2` | `MagickFormat.Cr2` (else misparsed as TIFF) | 84-87 |
| `.dng` | `MagickFormat.Dng` (else misparsed as TIFF) | 89-92 |
| `.gif` | `readSettings.FrameIndex = 0` (first frame only) | 94-98 |
| default | none | 100-101 |

`ConvertPdf` (112-156): rasterization DPI =
`BaseDpiForPdfConversion` (`200f`), and if `|ImageScale − 1| ≥ 0.005f` → `dpi *= ImageScale`
(116-123, logged as `Apply scale factor: {scaleFactor * 100}%`); the effective read density is
`new Density(dpi * PdfSuperSamplingRatio)` (126) — i.e. **200f × scaleFactor × 1**, scale folded into
rasterization instead of a second resample; then `UserState = Resources.ConversionStateReadDocument`
(“Read document”) while `images.Read`, `UserState = Resources.ConversionStateConversion` (“Conversion”)
while writing (128,138). `pageCount = images.Count` (136). Per page: log
`Write page {CurrentOutputFilePathIndex + 1}/{pageCount}.`; dead branch `if
(PdfSuperSamplingRatio > 1) image.Scale(new Percentage(100 / PdfSuperSamplingRatio))` (144-149);
`ConvertImage(image, ignoreScale: true)`; `CurrentOutputFilePathIndex++` (151-153).

`ConvertImage(image, ignoreScale = false)` (158-251), transforms in strict order, each guarded by
`IsRelevantSetting` (missing key = skip, §2.2):

1. **Scale** (162-171): when `!ignoreScale` and key present: `|ImageScale − 1| ≥ 0.005f` →
   `image.Scale(new Percentage(ImageScale * 100f))`.
2. **Rotation** (173-184): when key present: `|ImageRotation − 0| ≥ 0.05f` →
   `image.Rotate(−rotateAngleInDegrees)` — **negative** because ImageMagick rotates clockwise for
   positive angles while the app's semantics are counter-clockwise (matches `transpose=2` on the
   video path; comment at 180-181).
3. **Power-of-two clamp** (186-201): when `ImageClampSizePowerOf2` is true:
   `referenceSize = min(image.Width, image.Height)`; `size = 2; while (size * 2 <= referenceSize) size *= 2;`
   → `image.Scale(size, size)` (square!). (This is what the Ico chain uses.)
4. **Maximum size clamp** (204-216): when `ImageMaximumSize > 0`:
   `width = min(image.Width, max); height = min(image.Height, max); image.Scale(width, height)`.
   (Log text on 212 prints `{width}x{width}` for the target — a legacy typo; values used are width×height.)
5. **Per-format write settings** (219-247):

| OutputType | Applied | Line |
|---|---|---|
| Avif | `image.Quality = ImageQuality` (uint) | 221-223 |
| Png | `image.Quality = 95` (hard-coded) | 225-228 |
| Jpg | `image.Quality = ImageQuality` | 230-232 |
| Pdf | `image.Density = new Density(BaseDpiForPdfConversion)` (200 dpi; no quality key) | 234-237 |
| Webp | `image.Quality = ImageQuality` | 239-241 |
| anything else | `ConversionFailed(string.Format(Resources.ErrorUnsupportedOutputFormat, OutputType))` (`Unsupported output format '{0}'.`), unsubscribe progress, return without writing | 243-246 |

6. `image.Write(this.OutputFilePath)` (249); progress handler unsubscribed (250).

**Multi-page progress formula** (`Image_Progress`, 253-263): on each Magick.NET progress callback,
if `CancelIsRequested` → `eventArgs.Cancel = true`; else
`alreadyCompletedPages = CurrentOutputFilePathIndex / (float)pageCount;
Progress = alreadyCompletedPages + eventArgs.Progress.ToDouble() / (100f * pageCount)`.

### 4.2 `ConversionJob_Ico` (`ConversionJobs/ConversionJob_Ico.cs`)

Reality check versus the brief: there are **no ICO size lists, quality knobs, transparency flags or
PNG-in-ICO toggles in this file** (`ConversionJob_Ico.cs` is 85 lines and was read end-to-end). The
"what does an ICO actually contain" question is answered by the muxer, not by this app — so Phase 1.5
probed the bundled binary directly (`Middleware/ffmpeg/ffmpeg.exe`, `ffmpeg version
8.0.1-essentials_build-www.gyan.dev`). Measured facts, all reproduced with the exact legacy argument
shape `-n -progress pipe:1 -i "<png>" "<ico>"`:

| Probe | Input | Result |
|---|---|---|
| opaque 200×120 PNG | `pix_fmt rgb24` | 1 directory entry, `planes=1`, **`bits=24`**, payload starts `28 00 00 00` (40-byte `BITMAPINFOHEADER`), `biWidth=200`, `biHeight=240` (= 2 × 120: XOR + AND mask), `biCompression=0` (BI_RGB), `biSizeImage=72000` |
| alpha 128×128 PNG | `pix_fmt rgba` | 1 entry, **`bits=32`** (BGRA + AND mask), same DIB header shape |
| 500×320 PNG | any | **fails**: `[ico @ <ctx>] Unsupported dimensions 500x320 (dimensions cannot exceed 256x256)`, exit ≠ 0 → legacy `ParseFFMPEGOutput` failure sniffing (§ 3.4) matches the literal `"Unsupported dimensions"` and the job fails with the raw ffmpeg line |
| animated PNG/gif, 5 frames at one size | any | first frame written, second rejected: `[ico @ <ctx>] ICO already contains 1 images` → **one entry per distinct size**, and the app never feeds more than one size |
| same input with `-c:v png` | `rgba` | 1 entry, payload starts `89 50 4E 47` (PNG-in-ICO) — the codec, not the container, decides the encoding |

So the observable legacy ICO is a **single-entry, uncompressed BI_RGB DIB icon** (24 bpp when the
intermediate PNG is opaque, 32 bpp BGRA+AND when it carries alpha), at the power-of-two square size the
ImageMagick stage produced, and the 256 px cap is **load-bearing** (exceeding it is a hard conversion
failure, not a downgrade). "Multi-resolution icon ladder" and "PNG-compressed entries" are *not* what
File Converter 2.2.0 emits.

Measured payload sizes (Phase 1.5, four shapes): `200×120/rgb24` entry size 75,145 B; `256×256/rgb24`
205,064 B; `64×64/rgba` 16,992 B; `33×17/rgb24` 1,825 B. With `xorStride = ceil(w·bpp/8 / 4)·4` and an
**unpadded** mask row of `ceil(w/8)` bytes, the three multiples-of-8 cases measure exactly
`40 + xorStride·h + ceil(w/8)·h + 7h/8` (extra 105, 224, 56 bytes) while the odd width `33×17` measures
exactly `40 + xorStride·h + ceil(w/8)·h` (no extra). The cause of the `7h/8` slack was not determined
from the binary, and **byte-for-byte parity with the legacy muxer is explicitly out of scope** for the
port's encoder: the parity bar is "one 32-bit entry at the clamped size, renders in Explorer, `ffprobe`
reports one frame of that size" (see `docs/00` § 7.4).

`Initialize` (26-50):
1. Intermediate path: `PathHelpers.GenerateUniquePath(Path.GetTempPath() + Path.GetFileName(OutputFilePath) + ".png")` (36-38) — the *output* file name (with `.ico`) + `.png`.
2. Chained preset: `new ConversionPreset("To compatible image", OutputType.Png, ConversionPreset.InputTypes.ToArray())` (41), then **overrides** its two seeded keys: `ImageClampSizePowerOf2 = "True"` (42) and `ImageMaximumSize = "256"` (43).
3. `pngConversionJob = ConversionJobFactory.Create(intermediatePreset, InputFilePath)` → ImageMagick (§1.7 rule 8) ; `pngConversionJob.PrepareConversion(intermediateFilePath)` (44-45).
4. `icoConversionJob = new ConversionJob_FFMPEG(this.ConversionPreset /* OutputType.Ico */, intermediateFilePath)`; `icoConversionJob.PrepareConversion(this.OutputFilePath)` (48-49) → hits the empty-encoderArgs Ico template (§3.6), i.e. ffmpeg runs bare `-i in.png out.ico` and auto-selects its default codec for the ICO muxer — empirically **`bmp`**, which is why the shipped ICO is an uncompressed DIB, not a PNG wrapper (see the probe table above).

`Convert` (52-82): start png job; if its `State != Done` → `ConversionFailed(pngJob.ErrorMessage)`,
**no cleanup of the intermediate** (63-67); start ico job; same check (73-77); then
`File.Delete(intermediateFilePath)` after logging `Delete intermediate file {path}.` (79-81).
`Cancel` (18-24) propagates to both inner jobs. Because both inner jobs were prepared with an
explicit single output path, they never regenerate or uniquify the outer paths, and the outer job's
timestamp-clone/post-action handling (`ConversionJob.OnConversionSucceed`) still applies to
`OutputFilePaths[0]` of the ICO job itself.

The 256-px cap + power-of-two square clamp is the entire “size list / transparency” behavior at the
engine level: a 500×320 input becomes 256×256 after PO2 clamp (`min(500,320)=320 → size=256`), which is
also exactly what keeps the muxer under its 256×256 ceiling.

### 4.3 `ConversionJob_Gif` (`ConversionJobs/ConversionJob_Gif.cs`)

`Initialize` (27-64): extension lowered & dotted-stripped (36-37).
Branch condition (42): `Helpers.GetExtensionCategory(extension) == Image && extension != "png"`.

- **Image inputs other than png** (jpg, jpeg, bmp, cr2, heic, webp, and every other extension the
  `Image` category covers): intermediate
  `PathHelpers.GenerateUniquePath(Path.GetTempPath() + Path.GetFileName(OutputFilePath) + ".png")`
  (45-47); chained preset `new ConversionPreset("To compatible image", OutputType.Png,
  ConversionPreset.InputTypes.ToArray())` (50) — *no* size overrides; png job via factory (→
  ImageMagick); `PrepareConversion(intermediateFilePath)` (51-52); ffmpeg input = intermediate (54).
- **Any other input** (Video, Animated Image `gif` itself, png, Misc): ffmpeg input = original
  `InputFilePath` (56-59).
- In both cases: `gifConversionJob = new ConversionJob_FFMPEG(this.ConversionPreset /* OutputType.Gif */, inputFilePath)`; `PrepareConversion(this.OutputFilePath)` (62-63) → the 2-pass palette template (§3.6 Gif; the palette temp file + its deletion belong to the FFMPEG job).

`Convert` (66-108): launches progress-forwarding task first (73). If a png stage exists:
`UserState = Resources.ConversionStateReadIntputImage` (“Read input image” — the resource name has
the legacy typo “Intput”, `Resources.resx:403-404`), log `Convert image to PNG (intermediate format).`,
`pngConversionJob.StartConversion()`; if not Done → `ConversionFailed(pngJob.ErrorMessage)` and
return (75-88; intermediate PNG leaks on this failure path). Then log
`Convert png intermediate image to gif.` and start the ffmpeg job; if not Done →
`ConversionFailed(gifJob.ErrorMessage)`, return (90-98) — **the intermediate PNG is not deleted on
failure** (nor are ffmpeg's palette files, whose deletion is inside the ffmpeg job's exception flow
§3.3). Success: `File.Delete(intermediateFilePath)` with log (100-105); `updateProgress.Wait()` (107).

`UpdateProgress` (110-128): async loop while gif job not Done/Failed: mirror `Progress` from the png
job when it is InProgress; mirror `Progress` **and** `UserState` from the gif job when InProgress;
`await Task.Delay(40)` per cycle. `Cancel` (19-25) forwards to both jobs.

### 4.4 Office jobs: `ConversionJob_Office` + Word / Excel / PowerPoint

Base (`ConversionJobs/ConversionJob_Office.cs`): abstract; nested `ApplicationName { None, Word,
Excel, PowerPoint }` (15-22); `IsCancelable() => false` (29) — Office conversions cannot be
cancelled at all. `Initialize` (31-56) probes `Helpers.IsMicrosoftOfficeApplicationAvailable(Application)`
(`Helpers.cs:275-319`: registry `Software\Microsoft\Windows\CurrentVersion\App Paths\` +
`winword.exe` / `powerpnt.exe` / `excel.exe` / `None`→false, checked first in `HKEY_CURRENT_USER`,
then `HKEY_LOCAL_MACHINE`, non-empty default value = available) and on absence fails with the exact
resource string per app (40,44,48,52):

| Situation | Resource | English text (`Properties/Resources.resx:529-543`) |
|---|---|---|
| Word missing | `ErrorMicrosoftWordIsNotAvailable` | Microsoft Word must be installed in order to convert Word documents. |
| PowerPoint missing | `ErrorMicrosoftPowerPointIsNotAvailable` | Microsoft PowerPoint must be installed in order to convert PowerPoint documents. |
| Excel missing | `ErrorMicrosoftExcelIsNotAvailable` | Microsoft Excel must be installed in order to convert Excel documents. |
| other/`None` | `ErrorMicrosoftOfficeIsNotAvailable` | Microsoft Office must be installed in order to convert Office documents. |

`OnConversionFailed` (58-63) also quits the COM application. Office-app→extension mapping helper used
by the UI: `Helpers.GetOfficeApplicationCompatibleWithExtension` (`Helpers.cs:321-342`:
doc/docx/odt→Word, ppt/pptx/odp→PowerPoint, ods/xls/xlsx→Excel, else None).

Common pattern (identical in all three files):

- `Initialize` (Word 50-80, Excel 58-88, PowerPoint 49-79): if still Failed → return. If
  `OutputType == Pdf`: **no intermediate** — `intermediateFilePath = OutputFilePath` (the Office
  app itself writes the final PDF; `pdf2ImageConversionJob` stays null). Else:
  `intermediateFilePath = PathHelpers.GenerateUniquePath(Path.GetTempPath() + Path.GetFileNameWithoutExtension(InputFilePath) + ".pdf")`
  (Word 72-74, Excel 80-82, PowerPoint 71-73), and the chained preset is
  `new ConversionPreset("Pdf to image", this.ConversionPreset /* copy ctor */, "pdf")` (Word 76,
  Excel 84, PowerPoint 75) — same OutputType/settings/template as the user preset, InputTypes += pdf —
  then `pdf2ImageConversionJob = ConversionJobFactory.Create(intermediatePreset, intermediateFilePath)`
  (pdf input + Jpg/Png/Webp/Avif → ImageMagick; Ico → ConversionJob_Ico; Gif → ConversionJob_Gif;
  other outputs land on FFMPEG and will fail there or produce odd media) and
  `pdf2ImageConversionJob.PrepareConversion(this.OutputFilePaths)` — the **outer job's fully
  generated path list is handed to the chained job**, so per-page numbering comes from the outer
  `GetOutputFilesCount()` and the chained job does not uniquify anything itself.
- `Convert` (Word 82-151, Excel 90-148, PowerPoint 81-136): `UserState = Resources.ConversionStateReadDocument`;
  `TryLoadDocumentIfNecessary()` (instantiate app if null + open doc read-only; on null app →
  `ConversionFailed(Resources.ErrorUnableToUseMicrosoftOffice)` = “Fail to open document with
  Microsoft Office (check if your licence/installation is valid).”). Then `UserState =
  Resources.ConversionStateConversion`; export; close document; quit COM app.
  If a chained job exists: verify the intermediate PDF exists (else `ErrorCantFindOutputFiles`),
  start `UpdateProgress()` task (loop like §4.3 with `Task.Delay(40)`; Word 180-198 duplicates the
  same forwarding branch twice, lines 185-194 — the second also copies `UserState`; Excel 177-195
  and PowerPoint 162-180 identical), run chained job, propagate failure, then
  `File.Delete(intermediateFilePath)` and `updateProgress.Wait()`.

Per-application specifics:

| Aspect | Word (`ConversionJob_Word.cs`) | Excel (`ConversionJob_Excel.cs`) | PowerPoint (`ConversionJob_PowerPoint.cs`) |
|---|---|---|---|
| App object | `NetOffice.WordApi.Application { Visible = false }` (162-165) | `NetOffice.ExcelApi.Application { Visible = false }` (159-162) | `NetOffice.PowerPointApi.Application()` — **no Visible set** (147) |
| Open | `application.Documents.Open(InputFilePath, System.Reflection.Missing.Value, true)` — readOnly flag `true` (221) | `application.Workbooks.Open(InputFilePath, System.Reflection.Missing.Value, true)` (218) | `application.Presentations.Open(InputFilePath, readOnly: MsoTriState.msoTrue, untitled: msoFalse, withWindow: msoFalse)` (203) |
| Page count (`GetOutputFilesCount`, only when OutputType ≠ Pdf) | `document.ComputeStatistics(WdStatistic.wdStatisticPages)` → 1 output **per page** (45-47) | loop over `document.Sheets`, cast to `Excel.Worksheet`, `pagesCount = worksheet.PageSetup.Pages.Count` assigned **each iteration** → result = **last worksheet’s page count, not the sum** (45-55; legacy bug to preserve consciously) | `document.Slides.Count` → 1 output **per slide** (45-46) |
| Pdf output | returns 1 immediately (35-38) | 1 (35-38) | 1 (35-38) |
| Export call | `document.ExportAsFixedFormat(intermediateFilePath, WdExportFormat.wdExportFormatPDF, false, WdExportOptimizeFor.wdExportOptimizeForPrint, WdExportRange.wdExportAllDocument, 1, 1, WdExportItem.wdExportDocumentContent, true, true, WdExportCreateBookmarks.wdExportCreateHeadingBookmarks, true)` (104-114) | `document.ExportAsFixedFormat(XlFixedFormatType.xlTypePDF, intermediateFilePath)` (111) | `document.ExportAsFixedFormat(intermediateFilePath, PpFixedFormatType.ppFixedFormatTypePDF)` (99) |
| Close | `document.Close(WdSaveOptions.wdDoNotSaveChanges)`; `document = null` (117-118) | `document.Close(false)`; `document = null` (114-115) | `document.Close()`; `document = null` (102-103) |
| Word→single / multi outputs | doc→pdf: single; doc→png: N page files via chained ImageMagick | xls→png: N (last-sheet pages) files | ppt→png: N (slide count) files |
| TryLoad failure path in Convert | `ConversionFailed(ErrorUnableToUseMicrosoftOffice)` (91-95) | same (99-103) | same (90-94) |

All three override `IsCancelable() => false` again locally (Word `ConversionJob_Word.cs:31`, Excel
`ConversionJob_Excel.cs:31`, PowerPoint `ConversionJob_PowerPoint.cs:31`), so the cancel button is
permanently disabled for Office jobs (in addition to the base-class rule, `ConversionJob_Office.cs:29`).

### 4.5 `ConversionJob_ExtractCDA` (`ConversionJobs/ConversionJob_ExtractCDA.cs`)

Uses `Ripper.CDDrive` (Middleware `Ripper.dll`), `WaveLib.WaveWriter` + `WaveFormat` (Middleware
`yeti.mmedia.dll`). Hard-wires itself as the job for `.cda` inputs (factory rule 1).

- `InputPostConversionAction` overridden to always `None` (31-37) — you cannot delete/move a `.cda`
  stub; the `_TEMP` rename trick also never triggers because the generated `.mp3`/`.wav` path can
  never equal a `.cda` path.
- `Initialize` (46-115):
  1. drive letter from `PathHelpers.GetPathDriveLetter(InputFilePath)` (regex `[a-zA-Z]:\\`,
     `PathHelpers.cs:14,26-29`); empty → `ConversionFailed(ErrorFailToRetrieveInputPathDriveLetter)`
     (“Fail to retrieve input path drive letter.”) (56-61).
  2. `diskDrive = new Ripper.CDDrive(); diskDrive.CDRemoved += CdDriveCdRemoved` (65-66).
  3. letter must be in `Ripper.CDDrive.GetCDDriveLetters()`, else same failure (68-80).
  4. track number from `PathHelpers.GetCDATrackNumber` — regex
     `[a-zA-Z]:\\Track([0-9]+)\.cda` (`PathHelpers.cs:15,53-58`); exception →
     `ConversionFailed(ErrorFailToRetrieveTrackNumber)` (“Fail to retrieve track number from the cda
     input path.”) (82-92).
  5. `diskDrive.IsOpened` → `ErrorFailToUseCDDriveOpen` (“Fail to use the CD drive because it is
     opened.”) (94-98); `!diskDrive.Open(driveLetter)` →
     `string.Format(ErrorFailToReadCDDrive, driveLetter)` (“Fail to read cd drive '{0}'.”) (100-104).
  6. Intermediate: `GenerateUniquePath(Path.GetTempPath() + Path.GetFileName(OutputFilePath) + ".wav")` (106-109).
  7. Sub-job: `ConversionJobFactory.Create(this.ConversionPreset, intermediateFilePath)` (112) —
     the **full user preset** applied to a real `.wav`, so it re-enters the factory rules 5-9:
     Aac/Flac/Mp3/Ogg/Wav and Avi/Mkv/Mp4/Ogv/Webm presets land on rule 9 `ConversionJob_FFMPEG`;
     Ico/Gif/Pdf/Avif/Jpg/Png/Webp presets cannot reach this point at all, because the outer CDA
     job (and then the sub-job, wav being Audio category) fails the §1.6 compatibility gate for
     those output types.
     `PrepareConversion(this.OutputFilePath)` (113).
  8. Compression runs on a dedicated thread: `Helpers.InstantiateThread("CDACompressionThread", CompressAsync)` (114) — culture-stamped thread (§5.5).
- `Convert` (117-194): `UserState = Resources.ConversionStateExtraction` (“Extraction”); guards
  `IsCDReady()` / `Refresh()` / `LockCD()` each → `ErrorCDDriveNotReady` (“CD drive is not ready.”)
  (128-146). PCM contract: `WaveFormat(44100, 16, 2)` — 44.1 kHz, 16 bit, stereo (148);
  `WaveWriter(waveStream, waveFormat, diskDrive.TrackSize(cdaTrackNumber))` wrapping
  `FileStream(intermediateFilePath, FileMode.Create, FileAccess.Write)` (150-151);
  `diskDrive.ReadTrack(track, WriteWaveData, CdReadProgress)` streams raw audio; `WriteWaveData`
  forwards `eventArgs.Data[0..DataSize]` into the writer (196-199). Then `UnLockCD()` + `Close()`
  (158-160) and `StateFlags = ConversionFlags.None` (162) — releases the queue gate (§5.5). If the
  wav is missing afterwards → `ErrorCDAExtractionFailed` (“Audio CD track extraction failed.”)
  (164-168). Compression phase: `UserState = Resources.ConversionStateConversion`, start thread,
  then a **busy-wait loop with no sleep** copying `compressionConversionJob.Progress` until
  Done/Failed (176-182) — port to Go with a small ticker to avoid a hot spin. Failure →
  `ConversionFailed(subJob.ErrorMessage)` (184-188) (intermediate wav leaks); success → delete
  intermediate (190-193).
- `CdReadProgress` (201-212): cancel requested → `eventArgs.CancelRead = true`; else
  `Progress = BytesRead / Bytes2Read`; also cancels when state left InProgress.
- `CdDriveCdRemoved` (214-217): `ConversionFailed("The CD has been ejected.")` — hardcoded literal.
- `Cancel` (39-44): base + sub-job cancel.

ConversionFlags interplay (set in base `PrepareConversion`, `ConversionJob.cs:293-297`, via
`PathHelpers.IsOnCDDrive` (`PathHelpers.cs:31-51`, compares drive letter against
`Ripper.CDDrive.GetCDDriveLetters()`)): any job whose *input path* sits on a CD drive gets
`StateFlags = CdDriveExtraction`; the queue then serializes (§5.5).

---

## 5. JOB LIFECYCLE, FILE SAFETY & QUEUE CONCURRENCY

### 5.1 State machine (`ConversionJobs/ConversionState.cs:5-13` + `ConversionJobs/ConversionJob.cs`)

States: `Unknown`(7) `Ready`(9) `InProgress`(10) `Done`(11) `Failed`(12).

```
ctor(preset, input)                → Unknown, UserState = Resources.ConversionStatePrepareConversion
                                     ("Prepare conversion")            ConversionJob.cs:40-57
PrepareConversion()  success path  → Ready        (only if still Unknown: 310-313),
                                      UserState = ConversionStateInQueue ("In queue") 317-320
PrepareConversion()  failure paths → Failed  (compat 226-230, invalid path 249-254,
                                      CreateFolders 270-274, unique-path 279-286,
                                      Initialize throw 299-308)
StartConversion()                  → InProgress (330-338; requires Ready, else throws
                                      "Invalid conversion state.")
  Convert() throws                 → ConversionFailed(exception.Message) (344-347)
  Cancel() while InProgress        → Failed (ErrorCanceled) (370-379)
after Convert:
  Failed                           → OnConversionFailed(): delete every existing output file
                                      (351-354, 394-414)
  otherwise                        → OnConversionSucceed(): timestamp clone → post-action →
                                      Progress=1 → Done → UserState=ConversionStateDone
                                      ("Done") (355-358, 416-454)
terminal audit (360-367): Done but some outputs missing → log ErrorCantFindOutputFiles
                                      ("Can't find the output file(s).");
                          Failed but ≥1 output exists   → log ErrorConversionFailedWithOutput
                                      ("The conversion job failed but there is an output file
                                      that does exists.")
```

`ConversionFailed(msg)` (456-469) is idempotent: once Failed it never overwrites message/state.
State setter fires `PropertyChanged` and `cancelCommand.NotifyCanExecuteChanged()` marshalled to the
WPF dispatcher (96-106). Design-mode constructor (26-38) fabricates a fake in-progress job for XAML
preview (`UserState "Design Mode"`, progress 0.6) — no Go equivalent needed.

### 5.2 `PrepareConversion(params string[] outputFilePaths)` — full flow (`ConversionJob.cs:214-321`)

1. Null preset → throw `Exception("The conversion preset must be valid.")` (216-219).
2. `InputFilePath = initialInputPath` (221) — re-entrant safe.
3. Compatibility gate (§1.6, 223-230).
4. Explicit paths win: `outputFilePaths` assigned; if empty array → sized by
   `GetOutputFilesCount()` (virtual default 1, 381-384; ImageMagick pages §4.1; Office §4.4)
   (232-237).
5. Per slot (239-289): skip non-empty; else
   `path = preset.GenerateOutputFilePath(initialInputPath, index + 1, count)` (247) →
   `PathHelpers.IsPathValid(path)` using the full-path regex (§5.3) — fail →
   `ConversionFailed(ErrorInvalidOutputPath)` (“Invalid output path generated by output file path
   template.”) + log `Invalid output path generated: {path} from input: {InputFilePath}.`
   (249-254) →
   **`_TEMP` rename trick** (256-267): if `path == InputFilePath` and
   `InputPostConversionAction ∈ {MoveInArchiveFolder, Delete}`: split the *input* path,
   `InputFilePath = GenerateUniquePath(dirName + "_TEMP" + ext)` and
   `File.Move(initialInputPath, InputFilePath)` — frees the original name for the output and keeps a
   unique source for the later move/delete;
   `PathHelpers.CreateFolders(path)` — fail → `ErrorFailToCreateOutputPathFolders` (“Fail to create
   output path folders.”) (269-274);
   `path = PathHelpers.GenerateUniquePath(path, this.OutputFilePaths)` (blacklist = already-assigned
   outputs of this job) — exception → `ErrorFailToGenerateUniqueOutputPath` (“Fail to generate a
   unique output file path.”) (276-286).
6. `CurrentOutputFilePathIndex = 0` (291).
7. CD gate: `PathHelpers.IsOnCDDrive(InputFilePath)` → `StateFlags = CdDriveExtraction` (293-297).
8. `Initialize()` (virtual; per-job bodies in §3.1, §4.1, §4.2, §4.3, §4.4, §4.5); exception → `ErrorDuringJobInitialization`
   (“Error during conversion job initialization.”) + full trace log (299-308). Note: jobs that
   *inside* Initialize call `ConversionFailed` (missing ffmpeg, Office missing, CDA problems) leave
   state Failed; step 9 only promotes from Unknown.
9. `if (State == Unknown) State = Ready` (310-313); log
   `Job initialized: Preset: '{FullName}' Input: {InputFilePath} Output: {OutputFilePath}` (315);
   if not Failed → `UserState = ConversionStateInQueue` (317-320).

`OutputFilePath` accessor (73-94): empty list → `""`; `CurrentOutputFilePathIndex < 0` → first;
beyond end → last; else current.

### 5.3 Path safety primitives (`Application/FileConverter/PathHelpers.cs:14-19,60-140`)

Verbatim regexes:

```csharp
driveLetterRegex     = new Regex(@"[a-zA-Z]:\\");                                   // :14
cdaTrackNumberRegex  = new Regex(@"[a-zA-Z]:\\Track([0-9]+)\.cda");                // :15
pathRegex            = new Regex(@"^(?:\\\\[^\\/:*?""<>|\r\n]+\\|[a-zA-Z]:\\)(?:[^\\/:*?""<>|\r\n]+\\)*[^\.\\/:*?""<>|\r\n][^\\/:*?""<>|\r\n]*$"); // :16
filenameRegex        = new Regex(@"[^\\]*", RegexOptions.RightToLeft);              // :17
directoryRegex       = new Regex(@"^(?<drive>\\\\[^\\/:*?""""<>|\r\n]+\\|[A-Za-z]:\\)(?:(?<folders>[^\\]*)\\)*"); // :18
```

`IsPathValid(path)` = `pathRegex.IsMatch(path)` (60-63): the path must begin either with a UNC
server root (`\\` + server name + `\`) or with a drive letter root (`X:\`), continue through zero or
more folder segments terminated by backslashes, and end with a final name segment; every segment is
free of `\ / : * ? " < > | CR LF`; the final name must not start with `.`.

`GenerateUniquePath(path, params blacklist)` (98-111): while the file exists **or** equals a
blacklisted entry: `{base} ({index}){ext}` starting at index 2 and incrementing
(e.g. `out.png` → `out (2).png` → `out (3).png`).

`CreateFolders(filePath)` (113-140): walks `GetDrive` + `GetDirectories` captures (18), appends each
folder with a trailing `\`, creates any missing one (`Directory.CreateDirectory` inside try/catch);
any exception → log `Can't create directories for path {filePath}` → false.

### 5.4 Success/failure side effects (`ConversionJob.cs:394-454,479-506`)

`OnConversionFailed` (394-414): for each output slot that exists → `File.Delete`; per-file
try/catch logging `Can't delete file '{path}' after conversion job failure.` + exception text.
(The `_TEMP`-renamed input and intermediate temp files are **not** reverted here — intermediate
leaks are covered per job in §4.)

`OnConversionSucceed` (416-454):
1. `ChangeOutputFileTimestampToMatchOriginal()` (479-506): reads `File.GetCreationTimeUtc`,
   `GetLastAccessTimeUtc`, `GetLastWriteTimeUtc` from `InputFilePath`, then sets the same three UTC
   stamps on **every** output file (`SetCreationTimeUtc`/`SetLastAccessTimeUtc`/`SetLastWriteTimeUtc`),
   try/catch per file (`Can't change timestamp from file '{path}'`).
2. Post-conversion action (switch 423-446):
   - `None`: nothing.
   - `MoveInArchiveFolder` (428-440): `archivePath =
     Path.GetDirectoryName(initialInputPath) + "\\" + ConversionPreset.ConversionArchiveFolderName`;
     `ConversionArchiveFolderName` is **not** serialized: it always returns
     `Properties.Resources.ConversionArchives` — the localized string whose English value is
     `Conversion Archives` (`ConversionPreset.cs:238-245`; `Properties/Resources.resx:439-441`;
     translated per culture in the other `.resx` files). Create dir if missing;
     `newPath = PathHelpers.GenerateUniquePath(archivePath + "\\" + originalFileName)`;
     `File.Move(this.InputFilePath, newPath)` (moves the possibly `_TEMP`-renamed input); log
     `Input file moved in archive folder: '{newPath}'`.
   - `Delete` (442-445): `File.Delete(this.InputFilePath)`; log `Input file deleted:
     '{initialInputPath}'` (log quotes the *original* name even when the `_TEMP` path was removed).
3. `Progress = 1f; State = Done; UserState = Resources.ConversionStateDone` (“Done”) (450-453).

### 5.5 Execute / cancel semantics and job threading

- Cancel is driven exclusively by `CancelCommand` — a `RelayCommand(this.Cancel, this.IsCancelable)`
  built lazily (`ConversionJob.cs:158-169`) and bound to the XAML cancel button
  (`Controls/ConversionJobControl.xaml:59`). **No Keyboard.Escape binding exists anywhere.**
  `IsCancelable()` default: `State == InProgress` (`ConversionJob.cs:201`); Office jobs: always false
  (`ConversionJob_Office.cs:29` + each subclass). State changes re-evaluate CanExecute through the
  dispatcher (`ConversionJob.cs:104`).
- `Cancel()` (370-379): only acts when cancelable; sets `CancelIsRequested` **then immediately**
  marks the job Failed with `ErrorCanceled` (“Canceled.”). Backends observe the flag cooperatively:
  FFMPEG kills the process (`ConversionJob_FFMPEG.cs:453-456`), ImageMagick sets
  `eventArgs.Cancel` (`ConversionJob_ImageMagick.cs:255-258`), CDA sets `CancelRead`
  (`ConversionJob_ExtractCDA.cs:203-207`); Gif/Ico/CDA override `Cancel()` to forward to their inner
  jobs (`ConversionJob_Gif.cs:19-25`, `ConversionJob_Ico.cs:18-24`,
  `ConversionJob_ExtractCDA.cs:39-44`).
- `ExecuteConversionJob(object job)` (`Services/ConversionService.cs:159-181`): thread entry; bails
  with `Debug.LogError("Fail to execute conversion job.")` unless still `Ready`; wraps
  `StartConversion()` in try/catch logging `Failure during conversion: {exception}`.
- Thread creation helper `Helpers.InstantiateThread(name, start)` (`Helpers.cs:234-266`): new thread,
  `Name = name`, and when a language is configured, copies `CultureInfo` to
  `CurrentCulture`/`CurrentUICulture` of the new thread (so ffmpeg number formatting in child threads
  follows the app language).

**Queue (`Services/ConversionService.cs`) — concurrency model:**

- Thread-count decision at construction (35-42):
  `numberOfConversionThread = Settings.MaximumNumberOfSimultaneousConversions`; when `<= 0` →
  `Math.Max(1, Environment.ProcessorCount / 2)`. (The fallback log line 41 mistakenly prints the
  setting value again instead of the computed count — legacy logging bug, no behavioral impact.
  `MaximumNumberOfSimultaneousConversions` default is `0` in `Settings.cs:23` but `2` in the shipped
  `Settings.default.xml:3`.)
- `RegisterConversionJob(job)` (53-57): plain `List.Add` + `PropertyChanged(ConversionJobs)`; no
  lock. `ConversionJobs` exposed as `ReadOnlyCollection` (47-51).
- `ConvertFilesAsync()` (59-63): starts one queue thread named `ConversionQueueThread` running
  `ConvertFiles`.
- `ConvertFiles()` (65-157):
  1. Prepare phase: `PrepareConversion()` is called over the live job list
     (`for (int index = 0; index < this.ConversionJobs.Count; index++)`, 67-71 — the loop condition
     re-reads `Count` on every iteration, so a job registered *while preparation is still running*
     does get prepared). A job registered *after* this loop has finished never gets Prepared: it stays
     `Unknown`, counts as “finished” in the loop condition below, and is silently never converted —
     the CLI path (`Application.xaml.cs:426-432` registers, then `:110` starts) does not hit this, but
     a dynamic “append while running” from the UI would.
  2. Polling loop (76-137):
     - Aggregate flags: `conversionFlags |= job.StateFlags` for every `InProgress` job;
       `allJobAreFinished` = no job `Ready` and none `InProgress` (79-90).
     - Break when all finished (92-95).
     - Scan for the first `Ready` job where `CanStartConversion(conversionFlags)`; base rule
       (`ConversionJob.cs:209-212`): `(conversionFlags & ConversionFlags.CdDriveExtraction) == 0` —
       i.e. while a CD-extraction job is InProgress with the flag set, **no** queued job may start
       (CD drive is a mutex; the flag is cleared inside `ExtractCDA.Convert` after `Close()`,
       `ConversionJob_ExtractCDA.cs:162`, and again by `StartConversion` post-run,
       `ConversionJob.cs:349`).
     - Find a free slot in `Thread[numberOfConversionThread]`: slot free if entry `null` or
       `!IsAlive` (104-114); a fresh thread named after `job.GetType().Name` is stored in the slot.
     - `jobThread.Start(job)`, then **spin-wait `Thread.Sleep(20)`** while `job.State == Ready`
       (116-124) so the same job is never double-started and the next scan sees InProgress.
     - Record `job.OutputFilePath` in a `StringCollection` `files` (dedup via `Contains`) — recorded
       at *start* time, not at success (127-130). Then `break` to recompute flags (132).
     - `Thread.Sleep(50)` per idle cycle (136).
  3. Clipboard: if `Settings.CopyFilesInClipboardAfterConversion` and `files.Count > 0` →
     `Helpers.InstantiateThread("CopyFilesToClipboardThread", CopyFilesToClipboard)` with
     `SetApartmentState(ApartmentState.STA)` + `Start(files)` (139-145). The worker calls
     `System.Windows.Forms.Clipboard.SetFileDropList(files)` (188) — WinForms marshals this to the
     Win32 clipboard `CF_HDROP` format; STA is required; whole body try/catch-logged
     `Can't copy files to the clipboard.` (185-199). Thread is fire-and-forget (never joined).
     In the Go port: reproduce CF_HDROP semantics only if Windows shell parity matters; on other
     platforms no-op.
  4. Termination: `allConversionsSucceed = AND of (job.State == Done)` (147-151); fire
     `ConversionJobsTerminated(this, new ConversionJobsTerminatedEventArgs(allConversionsSucceed))`
     (153-156). **Payload correction vs. the parent brief:** the event carries only the boolean
     `AllConversionsSucceed` (`Services/ConversionJobsTerminatedEventArgs.cs:9-18`) — no list of
     successful output paths is attached; the successful/started path list exists only inside the
     queue for the clipboard step (and includes started-but-later-failed paths). Consumers:
     `Application.xaml.cs:109,452-495` — used only for auto-exit: when
     `Settings.ExitApplicationWhenConversionsFinished` and not cancelled and
     `AllConversionsSucceed`, counts down `DurationBetweenEndOfConversionsAndApplicationExit`
     (seconds, clamped 0..10 at load, `Settings.cs:242`) firing `OnApplicationTerminate` each second,
     then `Application.AskForShutdown()`.

### 5.6 Error codes and `Diagnostics.Debug.FirstErrorCode`

- `FirstErrorCode` (`Diagnostics/Debug.cs:49-53`) is set by `LogError(int errorCode, string message)`
  (87-95): first non-zero wins; message rendered `{message} (code 0x{errorCode:X})`; plain
  `LogError(string)` shows a WPF MessageBox but records **no** code. Shutdown propagates the code:
  `Application.Current.Shutdown(Debug.FirstErrorCode)` (`Application.xaml.cs:81`).
- Codes emitted (all `Application/FileConverter/Application.xaml.cs` unless noted):
  `0x01` invalid argument format (326); `0x02` invalid argument format / invalid conversion preset
  name (338, 412 — `Invalid conversion preset '{conversionPresetName}'.`);
  `0x03` can't read input files list (357); `0x04` can't load settings (391);
  `0x05` shell-extension register/unregister failure (`Helpers.cs:136,168`);
  `0x0B`/`0x0D` invalid format during registration CLI (278,298); `0x0C` failed to register shell
  extension (287); `0x0E` failed to unregister (307); `0x0F` post-install init failure (268).
- **No conversion failure emits an error code**: `ConversionFailed(message)` only logs; exit code
  stays 0
  unless initialization failed. `Debug.Assert(FirstErrorCode == 0)` after init
  (`Application.xaml.cs:396`).
- `OnConversionFailed` deletes outputs even when the failed job had already produced side files;
  the audit log (`ConversionJob.cs:360-367`) exists precisely to flag inconsistent states.

---

## 6. Ambiguities / discrepancies found while extracting

1. `ConversionJobs/ConversionJob_Ico.cs` contains no size list, quality or transparency switches —
   the ICO entry set is decided by ffmpeg's `ico` muxer, not by this app (§4.2). Phase 1.5 resolved
   the question empirically against the bundled `Middleware/ffmpeg/ffmpeg.exe`
   (`ffmpeg version 8.0.1-essentials_build-www.gyan.dev`, libavcodec 62.11.100): a bare
   `-i x.png out.ico` writes **exactly one directory entry** as a **BI_RGB (uncompressed) BMP DIB**
   payload — `planes=1`, `biHeight = 2 × height` (XOR + AND mask), `bits=24` from an opaque PNG,
   `bits=32` from an alpha PNG — and it **rejects any frame larger than 256×256** with
   `Unsupported dimensions WxH (dimensions cannot exceed 256x256)` (exit ≠ 0). So the brief's
   "256 px power-of-2 PNG frame(s) wrapped into ICO" is only half right: the PO2/256 clamp is real
   (engine-side, §4.1/§4.2) but the payload is a DIB, not a PNG, and there is no multi-resolution
   ladder. `documentation/specifications/00_MASTER_BLUEPRINT_GO_WAILS.md` § 7 locks the Go encoder to reproduce the
   single-entry DIB output byte-for-byte (with a PNG-in-ICO variant only if QA proves Explorer
   parity), and § 7.4 records the measured byte layout.
2. `ConversionJob_FFMPEG` `Jpg`/`Png` templates (§3.6) are unreachable through the factory (rule 8
   intercepts them); kept here because `ConversionJob_Ico`'s chained job and hand-built jobs could
   still route images to ffmpeg. Whether the Go port must reproduce them is a product decision.
3. `EnableVideo` key (`ConversionPreset.cs:621`) is declared but never seeded or read — dead.
4. `Settings.HardwareAccelerationMode` default `Off` (`Settings.cs:25`); AMF adds no `-hwaccel`
   argument (encoder-side only, `ConversionJob_FFMPEG.cs:288-293`) — intentional per the H.264 wiki
   comments but undocumented in source.
5. Excel worksheet page counting keeps only the last worksheet’s `Pages.Count`
   (`ConversionJob_Excel.cs:45-55`) — almost certainly a bug (should sum); flagged for
   fix-or-replicate decision.
6. `ConversionJob_Word.UpdateProgress` duplicates its forwarding block verbatim
   (`ConversionJob_Word.cs:185-194`); harmless, second copy also copies `UserState`.
7. Intermediate-file leaks on chained-job failure paths (§4.2/§4.3/§4.5): deliberate to replicate or
   fix in Go — source gives no cleanup on those branches.
8. `ffmpeg -progress pipe:1` targets stdout while the reader consumes stderr
   (`ConversionJob_FFMPEG.cs:82-84,449`); stdout is never read. In Go, leaving stdout unread can hit
   the 4 KB pipe-buffer deadlock that .NET happened to avoid — decide to drain or drop it.
9. The `durationRegex` requires a trailing `bitrate: N kb/s`; inputs where ffmpeg omits bitrate on
   the Duration line never enable progress (stays 0 until completion). Reproduce or improve.
10. `GetSupportedCultures`/Languages folder (`Helpers.cs:174-190`) and the localization of the
    “Conversion Archives” name are app-shell concerns outside this engine doc.
11. `FileConverter/Middleware/Ripper.dll`, `yeti.mmedia.dll` and `Markdown.Xaml.dll` are present in
    the snapshot (28,672 / 45,056 / 28,160 bytes) and are copied to the application directory by the
    normal assembly-reference build step; `Markdown.Xaml.dll` is UI-only. The engine's complete
    consumed API surface of the two audio DLLs is enumerated in §4.4/§4.5 and
    `PathHelpers.cs:41`: `Ripper.CDDrive` static `GetCDDriveLetters()`, instance
    `IsOpened/Open(letter)/IsCDReady()/Refresh()/LockCD()/TrackSize(track)/ReadTrack(track, onData,
    onProgress)/UnLockCD()/Close()` plus the `CDRemoved` event, `DataReadEventArgs.Data/DataSize`,
    `ReadProgressEventArgs.BytesRead/Bytes2Read/CancelRead`; and
    `WaveLib.WaveFormat(sampleRate, bitsPerSample, channels)` +
    `WaveLib.WaveWriter(stream, format, totalDataSize)` with `Write(byte[], offset, count)`. A Go
    port needs a native CD-DA reader implementing exactly that behavior (Windows ATAPI
    passthrough/ioctls).
