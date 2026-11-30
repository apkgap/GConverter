# PHASE 1: Parallel Reverse-Engineering Swarm (3-Angle Deep Dissection)

> **Usage**: Feed this prompt to your Swarm Coordinator (or run the 3 Agent briefs simultaneously across 3 Crush CLI / Codex / Subagent sessions from `file-converter-go/`).
> **Prerequisite**: Read `documentation/development/AGENTS.md` and `documentation/development/CRUSH.md` completely before executing any tool call.
> **Legacy Source Path**: `../FileConverter` (**STRICTLY READ-ONLY**).
> **Output Target**: `./docs/` (currently empty; populate with exhaustive, zero-omission blueprints).

---

## 🎯 Mission Objective

Reverse-engineer 100% of the legacy C# **File Converter v2.2.0** codebase in `../FileConverter` from **3 orthogonal angles simultaneously**, producing 3 exhaustive technical specification documents inside `./docs/`.

**ABSOLUTE RULE**: Do NOT summarize, skip, or paraphrase formulas, CLI flags, XML schemas, or preset lists. Every C# class, enum value, regex, bitrate/quality lookup formula, filename template token, and edge-case workaround MUST be extracted with exact source file + line references so Phase 2 engineers never have to read C# again.

---

## 🐝 Swarm Topology — Launch 3 Agents in Parallel

### 🔬 AGENT 1: Conversion Engine, Media Pipelines & Concurrency (`docs/01_CONVERSION_ENGINE_SPEC.md`)

**Owned Output File**: `./docs/01_CONVERSION_ENGINE_SPEC.md`

**Mandatory Legacy Files to Read in Full (`../FileConverter/Application/FileConverter/`)**:
- `OutputType.cs`, `InputPostConversionAction.cs`, `Helpers.cs`
- `ConversionPreset/ConversionPreset.cs`, `ConversionSettings.cs`, `ConversionSettingsOverride.cs`, `IConversionSettings.cs`
- `ConversionJobs/ConversionFlags.cs`, `ConversionState.cs`, `VideoEncodingSpeed.cs`
- `ConversionJobs/ConversionJob.cs`, `ConversionJobFactory.cs`
- `ConversionJobs/ConversionJob_FFMPEG.cs`, `ConversionJob_FFMPEG.Converters.cs`
- `ConversionJobs/ConversionJob_Gif.cs`, `ConversionJob_Ico.cs`, `ConversionJob_ImageMagick.cs`
- `ConversionJobs/ConversionJob_Office.cs`, `ConversionJob_Word.cs`, `ConversionJob_Excel.cs`, `ConversionJob_PowerPoint.cs`
- `ConversionJobs/ConversionJob_ExtractCDA.cs`
- `Services/IConversionService.cs`, `Services/ConversionService.cs`, `Services/ConversionJobsTerminatedEventArgs.cs`
- `Controls/EncodingMode.cs`

**Required Deliverables Inside `docs/01_CONVERSION_ENGINE_SPEC.md` (Zero Omissions Allowed)**:
1. **Complete Input/Output Compatibility Matrix**:
   - All **17 `OutputType` enum values** and all **61+ `CompatibleInputExtensions`** mapped to `InputCategoryNames` (`Audio`, `Video`, `Image`, `Animated Image`, `Document`, `Misc`).
   - Exact routing decision tree of `ConversionJobFactory.Create(preset, inputFilePath)` (notice priority order: extension checks `cda`, `docx/odt/doc`, `xlsx/ods/xls`, `pptx/odp/ppt` run *before* `OutputType` checks `Ico`, `Gif`, `Pdf`, `Avif/Jpg/Png/Webp`, fallback `FFMPEG`!).
   - Exact boolean logic of `Helpers.IsOutputTypeCompatibleWithCategory(outputType, category)`.
2. **Preset Settings Schema & Per-OutputType Defaults**:
   - Every constant in `ConversionPreset.ConversionSettingKeys` (`AudioEncodingMode`, `AudioBitrate`, `AudioChannelCount`, `ImageQuality`, `ImageScale`, `ImageRotation`, `ImageClampSizePowerOf2`, `ImageMaximumSize`, `VideoQuality`, `VideoEncodingSpeed`, `VideoScale`, `VideoRotation`, `VideoFramesPerSecond`, `FFMPEGCustomCommand`, `EnableAudio`, `EnableVideo`, `EnableFFMPEGCustomCommand`).
   - Complete table of `InitializeDefaultSettings(OutputType)` showing every default key/value for every single `OutputType`, plus legacy key aliases (`Bitrate` -> `AudioBitrate`, `Encoding` -> `AudioEncodingMode`).
3. **Exact FFmpeg Pipeline & Mathematical Converters**:
   - Exact CLI argument templates for every `OutputType` handled by `ConversionJob_FFMPEG.cs` (`Aac`, `Avi`, `Flac`, `Gif` 2-pass `palettegen`/`paletteuse`, `Ico`, `Jpg`, `Mp3` VBR/CBR, `Mp4`, `Mkv`, `Ogg`, `Ogv`, `Wav` 8/16/24/32-bit, `Webm`, and `EnableFFMPEGCustomCommand` override).
   - **Every single mathematical conversion method** from `ConversionJob_FFMPEG.Converters.cs`: `AACBitrateToQualityIndex`, `MP3VBRBitrateToQualityIndex`, `OGGVorbisBitrateToQualityIndex`, `MPEG4QualityToQualityIndex`, `JPGQualityToQualityIndex`, H.264 CRF / NVENC (`CUDA`) / AMF (`AMF`) hardware acceleration encoder flags, `ComputeTransformArgs` (scale + rotation `transpose` logic), `ComputeAudioChannelArgs`, metadata flags (`-id3v2_version 3 -write_id3v1 1`, `-write_apetag 1`).
   - Exact `durationRegex` and `progressRegex` / `-progress pipe:1` parsing and multi-pass progress calculation (`FFMpegPass`).
4. **Exact ImageMagick, ICO, GIF, Office & CDA Pipelines**:
   - `ConversionJob_ImageMagick.cs`: PDF Ghostscript setup, `GetOutputFilesCount()` multi-page PDF detection, `BaseDpiForPdfConversion = 200f * scaleFactor`, explicit format hints (`.avif`, `.cr2`, `.dng`, `.gif` frame `0`), `ImageScale` threshold (`>= 0.005f`), counter-clockwise rotation (`image.Rotate(-rotateAngleInDegrees)` when `>= 0.05f`), `ImageClampSizePowerOf2` power-of-2 loop on `min(width, height)`, `ImageMaximumSize` clamp, PNG quality `95`, JPG/WebP/AVIF quality, PDF output `200dpi`, multi-page progress calculation.
   - Full internal logic of `ConversionJob_Ico.cs`, `ConversionJob_Gif.cs`, `ConversionJob_Office.cs` (+ Word/Excel/PowerPoint intermediate file chaining), and `ConversionJob_ExtractCDA.cs`.
5. **Job Lifecycle, File Safety & Queue Concurrency**:
   - `ConversionJob.cs` state machine (`Unknown` -> `Ready` -> `InProgress` -> `Done` / `Failed`), `PrepareConversion` (`inputPath == outputPath` `_TEMP` rename trick when Delete/Archive is set), `ChangeOutputFileTimestampToMatchOriginal` (UTC Creation/LastAccess/LastWrite), `InputPostConversionAction` (`None`, `MoveInArchiveFolder` into localized `Conversion Archives` subfolder, `Delete`), `OnConversionFailed` partial output cleanup, and `Cancel()`.
   - `ConversionService.cs` thread pool sizing (`MaximumNumberOfSimultaneousConversions`, fallback `max(1, ProcessorCount / 2)`), `ConversionFlags.CdDriveExtraction` mutex lock, and `CopyFilesToClipboard` (`CF_HDROP` STA clipboard drop list).

---

### 🪟 AGENT 2: Windows Shell Extension, CLI Protocol, XML Settings & Template Engine (`docs/02_SHELL_CLI_CONFIG_SPEC.md`)

**Owned Output File**: `./docs/02_SHELL_CLI_CONFIG_SPEC.md`

**Mandatory Legacy Files to Read in Full (`../FileConverter/`)**:
- `Application/FileConverterExtension/FileConverterExtension.cs`, `ConversionPresetReference.cs`, `PathHelpers.cs`, `XmlHelpers.cs`, `app.manifest`
- `Application/FileConverter/Application.xaml.cs`, `ApplicationTerminateArgs.cs`
- `Application/FileConverter/PathHelpers.cs`, `Registry.cs`, `XmlHelpers.cs`, `IXmlSerializable.cs`, `Version.cs`
- `Application/FileConverter/Settings.cs`, `Settings.default.xml` (**read the entire 2,117-line file!**)
- `Application/FileConverter/Services/ISettingsService.cs`, `SettingsService.cs`, `SettingsService.Migration.cs`
- `PresetSamples/To24fpsMp4.xml`, `To48kSampleRateWav.xml`, `ToLowBitrateMp3.xml`
- `Installer/Product.wxs`, `Installer/DebugInstaller.bat`

**Required Deliverables Inside `docs/02_SHELL_CLI_CONFIG_SPEC.md` (Zero Omissions Allowed)**:
1. **CLI Protocol & Exit/Error Codes**:
   - Every command-line flag in `Application.xaml.cs` (`--post-install-init`, `--register-shell-extension <path>`, `--unregister-shell-extension <path>`, `--version`, `--settings`, `--conversion-preset <name>`, `--input-files <txtPath>`, `--verbose`, positional file arguments, and 0-arg `Help` launch).
   - Complete table of hex error codes (`0x01` through `0x0F`) and shutdown conditions.
2. **Windows Context Menu Extension Mechanics & 500+ File Scaling Strategy**:
   - Legacy `FileConverterExtension.cs` COM Shell Extension (`CLSID {AF9B72B5-F4E4-44B0-A3D9-B55B748EFE90}`):
     - `CanShowMenu()` fast check.
     - `RefreshPresetList()` **Multi-File Intersection Rule**: `menuEntry.Enabled = (menuEntry.ExtensionRefCount == this.extensionCache.Count)` — presets appear if they match *any* selected file extension, but are **enabled** ONLY if they support *every* distinct extension in the user's current selection!
     - Nested submenu folder tree creation from `PresetReference.Folders` (`/`-delimited `FullName`), zero-width space `\u200B` uniqueness suffix, `DisplayPresetIcons` registry toggle, separator, and `"Configure presets..."` item.
     - **8,000-char CLI Limit Workaround**: Exact logic when `stringBuilder.Length >= 8000` -> creating `%TEMP%\file-converter-input-list[-N].txt` (UTF-8 line-per-path), passing `--input-files`, and deleting temp file on `Process.Exited`.
   - **Modernization Blueprint for Go + Wails on Windows 10 & Windows 11**:
     - Explain both Classic Context Menu (`HKCU\Software\Classes\*\shell` / COM InprocServer32 DLL or C++/Go native shell handler) AND Windows 11 `IExplorerCommand` / Sparse Package considerations, plus how Wails `SingleInstanceLock` + Named Pipe coalescing prevents Windows Explorer multi-verb storms when selecting **500+ files**.
3. **Complete XML Settings v4 Schema, Default Presets Catalog & Migrations**:
   - Exact XML structure of `Settings.default.xml`, `%LOCALAPPDATA%\FileConverter\Settings.user.xml`, and `%LOCALAPPDATA%\FileConverter\Registry.xml`, plus Windows Registry keys under `HKCU\Software\FileConverter` (`Path`, `DisplayPresetIcons`) and `Product.wxs`.
   - **Complete Table of ALL Default Presets** in `Settings.default.xml` (do NOT skip a single preset: list exact `Name`, `OutputType`, `InputTypes`, `OutputFileNameTemplate`, `InputPostConversionAction`, and every `<Settings Key="..." Value="..." />`).
   - Exact XML version migration rules from `SettingsService.Migration.cs` (`v1 -> v2 -> v3 -> v4`) and `Settings.Merge()` / `Settings.Clean()` / `PostInstallationInitialization()`.
4. **Output Filename Template Engine (`PathHelpers.cs`)**:
   - Every single replacement token and order of operations in `GenerateFilePathFromTemplate`:
     - `(path)`, `(p)`, `(filename)`, `(f)`, `(F)`, `(outputext)`, `(o)`, `(O)`, `(inputext)`, `(i)`, `(I)`
     - `(p:d)`, `(p:documents)`, `(p:m)`, `(p:music)`, `(p:v)`, `(p:videos)`, `(p:p)`, `(p:pictures)`
     - Ancestor folder indexing `(d0)`, `(d1)`..`(dN)` and uppercase `(D0)`..`(DN)` (document exact index math `directories.Length - index - 1`!)
     - Page/item numbering `(n:i)` (`numberIndex`), `(n:c)` (`numberMax`)
     - Date formatting regex `\(d:(?<format>[^)]*)\)` including `.Replace('/', '-').Replace(':', '\'')` sanitization!
   - Exact collision avoidance algorithm in `GenerateUniquePath(path, blacklist)` (`" (2)"`, `" (3)"`) and regex validation in `IsPathValid`.

---

### 🎨 AGENT 3: UI/UX Flows, MVVM State, Dynamic Controls & Localization (`docs/03_UI_UX_STATE_SPEC.md`)

**Owned Output File**: `./docs/03_UI_UX_STATE_SPEC.md`

**Mandatory Legacy Files to Read in Full (`../FileConverter/Application/FileConverter/`)**:
- `Application.xaml`, `Pages.cs`
- `Views/MainWindow.xaml`, `MainWindow.xaml.cs`
- `Views/SettingsWindow.xaml`, `SettingsWindow.xaml.cs`
- `Views/DiagnosticsWindow.xaml`, `DiagnosticsWindow.xaml.cs`
- `Views/HelpWindow.xaml`, `HelpWindow.xaml.cs`
- `Views/UpgradeWindow.xaml`, `UpgradeWindow.xaml.cs`
- `Views/BindableSelectedItemBehavior.cs`, `Views/DragDropExtension.cs`
- `Views/Resources/Colors.xaml`, `ConversionPresetTemplates.xaml`, `CustomStyles.xaml`
- `Controls/ConversionJobControl.xaml(.cs)`, `EncodingQualitySliderControl.xaml(.cs)`, `IconButton.cs`
- `ViewModels/*.cs` (`MainViewModel.cs`, `SettingsViewModel.cs`, `PresetNode.cs`, `InputExtensionCategory.cs`, `InputExtension.cs`, `OutputTypeViewModel.cs`, `DiagnosticsViewModel.cs`, `HelpViewModel.cs`, `UpgradeViewModel.cs`, `ViewModelLocator.cs`)
- `ValueConverters/*.cs` & `ValueConverters/Generic/*.cs` (especially `ConversionSettingsRelevant.cs`, `ConversionSettingsToString.cs`, `ConversionJobToEstimatedRemainingDuration.cs`, `ConversionJobsToProgressState.cs`, `ConversionJobsToProgressValue.cs`, `ConversionStateToBrush.cs`, `BitrateToString.cs`, `HardwareAccelerationModeToString.cs`)
- `Properties/Resources.resx` (all English UI strings & error messages) + list of all 24 supported `.resx` locales.

**Required Deliverables Inside `docs/03_UI_UX_STATE_SPEC.md` (Zero Omissions Allowed)**:
1. **Window & Navigation Architecture**:
   - Lifecycle, dimensions, modal/singleton flags (`NavigationService.RegisterPage`), keyboard shortcuts, and close behaviors of all 5 windows (`Main`, `Settings`, `Diagnostics`, `Help`, `Upgrade`).
2. **Main Conversion Queue Window (`MainWindow` + `ConversionJobControl`)**:
   - Exact layout, job row anatomy, visual color palette (`Colors.xaml` hex codes & `ConversionStateToBrush` for `Unknown`, `Ready`, `InProgress`, `Done`, `Failed`).
   - Exact **ETA / Remaining Time Formula** from `ConversionJobToEstimatedRemainingDuration.cs` and taskbar overall progress math from `ConversionJobsToProgressValue.cs` / `ConversionJobsToProgressState.cs`.
   - **Auto-Exit Countdown UX**: How `ExitApplicationWhenConversionsFinished` + `DurationBetweenEndOfConversionsAndApplicationExit` (0–10s) renders in UI, and every user event (mouse click, scroll, cancel button, opening settings/diagnostics) that triggers `CancelAutoExit()`.
   - **500+ Item Virtualization Spec**: React virtual list requirements so 500+ simultaneous jobs never lag the DOM, plus throttled/batched event updates (e.g., 60Hz / 100ms UI state flush) from Wails backend.
3. **Settings & Preset Editor Window (`SettingsWindow` + `ConversionPresetTemplates.xaml`)**:
   - Left pane: Hierarchical `PresetNode` tree (Folders + Presets), drag-and-drop reordering/re-parenting rules (`DragDropExtension.cs`), Add Preset, Add Folder, Duplicate, Delete, Import XML, Export XML, Move Up/Down.
   - Right pane — Preset Inspector:
     - Input Extensions selector grouped by `InputExtensionCategory` (tri-state category checkbox: all/some/none selected!).
     - Output Type selector (`OutputTypeViewModel`).
     - **Exact Dynamic Control Visibility & Slider Matrix**: Document every control in `ConversionPresetTemplates.xaml` + `EncodingQualitySliderControl.xaml.cs` + `ConversionSettingsRelevant.cs` (exact min, max, step, tick marks, unit formatting for Audio VBR/CBR/WAV bit-depth, Video Quality CRF/qscale, Encoding Speed dropdown, Scale %, Rotation `0°/90°/180°/270°`, FPS, Image Quality, Power-of-2 checkbox, Max Size px, Post-Conversion Action dropdown, Output Filename Template input with live preview & token cheat-sheet, Custom FFmpeg command toggle & textbox).
   - Global Application Settings tab/section: Language selector, `MaximumNumberOfSimultaneousConversions`, `ExitApplicationWhenConversionsFinished` + delay slider, `CopyFilesInClipboardAfterConversion`, `HardwareAccelerationMode` (`Off`, `CUDA`, `AMF`), `DisplayPresetIcons` (Registry), `CheckUpgradeAtStartup`.
4. **Diagnostics, Help & Localization Spec**:
   - `DiagnosticsWindow` real-time log viewer + copy/export log.
   - `HelpWindow` onboarding flow when user launches `.exe` directly without selecting files.
   - Complete key-value catalog of critical UI & error strings from `Resources.resx` and i18n JSON structure for React (supporting English + Thai + legacy locales).

---

## ✅ Completion Criteria for Phase 1

Before reporting completion:
1. Verify all 3 files exist in `./docs/`:
   - `./docs/01_CONVERSION_ENGINE_SPEC.md`
   - `./docs/02_SHELL_CLI_CONFIG_SPEC.md`
   - `./docs/03_UI_UX_STATE_SPEC.md`
2. Run a check confirming **zero** forbidden lazy strings (`TODO`, `TBD`, `...`, `etc.`, `similar to above`) appear in `./docs/*.md`.
3. Confirm `../FileConverter` has zero modified or untracked files (`git -C ../FileConverter status --short` must be empty).
