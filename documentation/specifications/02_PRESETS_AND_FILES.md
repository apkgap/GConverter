# 02 — Presets/Settings Data & File-Path Template Engine

Phase-1 reverse-engineering specification, AGENT 2 deliverable.
Source of truth: legacy C# app **File Converter v2.2.0** under `FileConverter/` (read-only).
All `file:line` references below are **relative to `FileConverter/`** unless stated otherwise.
Conversion *engine* semantics (how settings keys are translated to ffmpeg/ImageMagick arguments) are owned by doc 01; this document covers **data, persistence, migration, and path/template logic** only.

Application version constants: `Application/FileConverter/Application.xaml.cs:38-43` → `Version { Major=2, Minor=2, Patch=0 }`. Settings schema version: `Application/FileConverter/Settings.cs:16` → `public const int Version = 4;`.

---

## 1. SETTINGS STORAGE TOPOLOGY

### 1.1 File inventory

| Artifact | Exact location | Resolved by | Written by | Read by |
|---|---|---|---|---|
| Default settings catalog | `<dir of FileConverter.exe>\Settings.default.xml` | `Application/FileConverterExtension/PathHelpers.cs:16-28` (`DefaultSettingsFilePath` = `Path.Combine(Path.GetDirectoryName(FileConverterPath), "Settings.default.xml")`; returns `null` if `FileConverterPath` is empty) | Never by the app. Installed by MSI (`Installer/Product.wxs:154-156`, component GUID `{AD58807A-2AE2-48BE-AB55-9BDE9BBE37F3}`, `File Id="Settings.default.xml"`, `Source="$(var.FileConverter.ProjectDir)\Settings.default.xml"`). During development the build copies it next to the exe (`Application/FileConverter/FileConverter.csproj:422-429`, post-build line `copy /Y "$(ProjectDir)Settings.default.xml" "$(TargetDir)Settings.default.xml"` at line 425). | `SettingsService.Load` fallback (`Services/SettingsService.cs:164-181`), `SettingsService.PostInstallationInitialization` (`Services/SettingsService.cs:47-64`), shell extension fallback (`FileConverterExtension/FileConverterExtension.cs:261-268`) |
| User settings | `%LOCALAPPDATA%\FileConverter\Settings.user.xml` | `Application/FileConverterExtension/PathHelpers.cs:14`: `UserSettingsFilePath => Path.Combine(GetUserDataFolderPath, "Settings.user.xml")`; `GetUserDataFolderPath` (`PathHelpers.cs:60-74`) = `Environment.SpecialFolder.LocalApplicationData` + `\FileConverter` and **creates the directory if missing** (`PathHelpers.cs:67-70`) | `SettingsService.Save` (`Services/SettingsService.cs:186-203`) via copy of the temp file (line 199). Triggers: (a) installer custom action `--post-install-init` → `PostInstallationInitialization` → `Save(settings)` (`Services/SettingsService.cs:104`; wired in `Application.xaml.cs:264-272` and `Installer/Product.wxs:19` + sequence `Product.wxs:34`, "Initialize conversion presets" `Product.wxs:25`); (b) Settings UI Save button → `SaveSettings()` (`Services/SettingsService.cs:107-110`, caller `ViewModels/SettingsViewModel.cs:474-486`); (c) automatic save right after a version migration inside `Load` (`Services/SettingsService.cs:153-160`, `this.Save(userSettings)` at line 159). | app `Load` (`Services/SettingsService.cs:121-161`), extension `LoadExtensionSettingsIfNecessary` (`FileConverterExtension/FileConverterExtension.cs:241-269`) |
| Save-staging temp file | `%LOCALAPPDATA%\FileConverter\Settings.temp.xml` | `SettingsService.UserSettingsTemporaryFilePath` (`Services/SettingsService.cs:31-39`, `Path.Combine(GetUserDataFolderPath, "Settings.temp.xml")`) | `Save` writes the XML here first (`Services/SettingsService.cs:195-196`), then `File.Copy(temp, UserSettingsFilePath, overwrite=true)` (line 199) and `File.Delete(temp)` (line 200). Comment at line 195: "Save the settings in a temporary files (we'll write the settings file when we'll succeed to write the registry keys)." If the copy throws, the temp file is left behind. | never re-read |
| App-level key/value store | `%LOCALAPPDATA%\FileConverter\Registry.xml` | `Registry.GetUserRegistryFilePath` (`Registry.cs:83-91`), `Path.Combine(FileConverterExtension.PathHelpers.GetUserDataFolderPath, "Registry.xml")` | `Registry.Dispose` → `XmlHelpers.SaveToFile("Registry", path, this)` (`Registry.cs:135-148`). `Dispose` is only invoked from the **finalizer** `~Registry` (`Registry.cs:16-20`); there is no explicit Dispose call in the codebase, so persistence is GC-timing dependent. | `Registry.Load` (`Registry.cs:150-174`) on first access to `Registry.Instance` (`Registry.cs:70-81`) |
| Diagnostics folder | `%LOCALAPPDATA%\FileConverter\Diagnostics-HhMmSs\` | `Diagnostics/Debug.cs:40-44`: folder name `$"Diagnostics-{DateTime.Now.Hour}h{DateTime.Now.Minute}m{DateTime.Now.Second}s"`, made unique with `PathHelpers.GenerateUniquePath` (line 43) then `Directory.CreateDirectory` (line 44). Old `Diagnostics-*` directories older than 1 day are deleted at startup (`Debug.cs:27-38`, pattern `"Diagnostics-*"`, `TimeSpan(1,0,0,0)`). | Every app run (static ctor of `Diagnostics.Debug`) | `Diagnostics{id}.log` files inside it (`Diagnostics/DiagnosticsData.cs:60-67`, path `Path.Combine(diagnosticsFolderPath, $"Diagnostics{id}.log")`, also passed through `GenerateUniquePath` at line 63) |
| Shell-extension input-list temp file | `%TEMP%\file-converter-input-list.txt`; if it exists, `-1.txt`, `-2.txt`, and onward, incrementing an index until the name is free | `FileConverterExtension/FileConverterExtension.cs:340-346` (`Path.GetTempPath()`), used only when the constructed command line would exceed `MaximumProcessArgumentsLength = 8000` (line 24, check at line 333) | Extension, when launching the exe with `--input-files <path>` (lines 348-360) | FileConverter.exe (`Application.xaml.cs:335-363`); extension deletes it on process exit (`FileConverterExtension.cs:374-387`) |
| Upgrade manifest (informational) | `version.xml` / `version (x86).xml` at repo root, downloaded from GitHub raw | `Services/UpgradeService.cs:160-198`: URI = `BaseURI` (`UpgradeService.cs:20-24`: master branch, or `integration` branch under `#if DEBUG`) + `"version.xml"` (or `"version (x86).xml"` when `BUILD32`, lines 162-166) | n/a (remote) | `UpgradeService.DownloadLatestVersionDescription` parses with root override `"Version"` into `UpgradeVersionDescription` |

There is **no separate per-extension cache file**: the shell extension reads the *same* `Settings.user.xml` / `Settings.default.xml` files and deserializes them into `PresetReference[]` (see § 1.3 and § 2.6). (The CHANGELOG confirms: “Rework extension so it uses the settings file on disk instead of registry settings”, `CHANGELOG.md:83`.)

### 1.2 Windows registry values (`HKCU\Software\FileConverter`)

| Value | Written by | Read by | Fallback when absent |
|---|---|---|---|
| `Path` (REG_SZ = full path to FileConverter.exe) | Only the MSI: `Installer/Product.wxs:168-172` — component `Id="RegistryEntries"` GUID `{1862E9DC-1B37-4AFD-85BF-2E9CFFAFA9F8}`: `<RegistryKey Root="HKCU" Key="Software\FileConverter" ForceDeleteOnUninstall="yes"><RegistryValue Name="Path" Type="string" Value="[INSTALLFOLDER]FileConverter.exe" /></RegistryKey>`. Nothing in the C# code writes it. | `FileConverterExtension/PathHelpers.cs:47-58` (`FileConverterPath` = cached `FileConverterRegistryKey.GetValue("Path") as string`), used to locate `Settings.default.xml` (`PathHelpers.cs:16-28`) and to launch the exe (`FileConverterExtension.cs:273-298, 302-373`) | `FileConverterRegistryKey` getter (`PathHelpers.cs:30-45`) throws `Exception("Can't retrieve the file converter registry entry.")` — precisely: `throw new Exception("Can't retrieve file converter registry entry.")` (line 39) when `Registry.CurrentUser.OpenSubKey(@"Software\FileConverter")` returns null. In the extension, the throw is swallowed inside the silent `catch { }` around the default-settings load (`FileConverterExtension.cs:261-268`), leaving `presetReferences == null` (latent `NullReferenceException` in `CanShowMenu`, `FileConverterExtension.cs:78-91`). In the app, `SettingsService.cs:165` accesses `DefaultSettingsFilePath` **outside** a try-block when no user file exists → unhandled exception during service construction; `--post-install-init` likewise at `Services/SettingsService.cs:48` → custom action fails (`Product.wxs:19` has `Return="check"`). |
| `DisplayPresetIcons` (REG_SZ bool text) | **Not written by anything in this repository.** Legacy knob; a user may set it manually. | `FileConverterExtension/FileConverterExtension.cs:45-62` (`DisplayPresetIcons` property, consumed at line 97 to attach `Properties.Resources.PresetIcon` to each menu item, lines 159-162) | `null` value → `false` (lines 50-53); non-parseable text → `bool.TryParse` fails → `false` (lines 55-58). Missing HKCU key → same throw as above (the property getter has no local try/catch). |

The app's own "registry" concept (`Registry.cs`, stored in `Registry.xml`, § 2.5) is **unrelated** to `HKCU\Software\FileConverter`; `Registry.xml` is a plain XML file, merged with nothing, and never read by the extension.

### 1.3 Extension settings load (`FileConverterExtension.cs:241-269`, `LoadExtensionSettingsIfNecessary`)

1. If `presetReferences != null`, return (cached per COM object instance, lines 243-246).
2. If `File.Exists(PathHelpers.UserSettingsFilePath)` → `XmlHelpers.LoadFromFile<PresetReference[]>("Settings", UserSettingsFilePath, out presetReferences)` (line 252). Any exception → silently ignored, fall through (lines 255-258, comment "Can't handle this error in the explorer extension.").
3. Else/after failure → same load from `PathHelpers.DefaultSettingsFilePath` (line 263), exceptions silently swallowed (265-268).
The `PresetReference[]` deserialization (root overridden to `Settings`) picks up only `<ConversionPreset>` children (`Name` attribute + `<InputTypes>` elements) and ignores every other element/attribute in the file — see § 2.6. Menu enablement logic: a preset is enabled iff its `InputTypes` contains **every** distinct extension of the selection (`FileConverterExtension.cs:207-239`, esp. 237: `menuEntry.Enabled = menuEntry.ExtensionRefCount == this.extensionCache.Count`); extensions are lower-cased at line 201 (`extension.Substring(1).ToLowerInvariant()`).

### 1.4 Corrupt / missing settings behavior (exact code paths)

* **User file exists but fails to deserialize at app start** — `SettingsService.Load` catch block (`Services/SettingsService.cs:134-151`): shows `MessageBox.Show(Resources.ErrorCantLoadSettings, Resources.Error, YesNo, Exclamation)`.
  * Message text: "Can't load file converter user settings. Do you want to fall back to default settings ?" (`Properties/Resources.resx:589-591`), caption "Error" (`Resources.resx:586-588`).
  * **Yes** → `File.Delete(UserSettingsFilePath)` then recursive `return this.Load()` (lines 142-146) → user file absent → default-file branch runs (lines 162-181).
  * **No** → `return null` (lines 147-150) → `SettingsService.Settings == null` → in `Application.RunConversions` (`Application.xaml.cs:388-394`): `Debug.LogError(errorCode: 0x04, "Can't load File Converter settings. The application will now shutdown, if you want to fix the problem yourself please edit or delete the file: C:\Users\UserName\AppData\Local\FileConverter\Settings.user.xml.")` then `Application.AskForShutdown()`.
* **User file exists but fails to deserialize during `--post-install-init`** — `Services/SettingsService.cs:70-77`: exception → **silent auto-delete** `File.Delete(FileConverterExtension.PathHelpers.UserSettingsFilePath)` (line 76), no dialog; `userSettings` stays `null` → line 103 falls back to pure `defaultSettings` → `Save` rebuilds `Settings.user.xml`.
* **`Settings.default.xml` missing/corrupt**:
  * In `Load` (first run, no user file): corrupt → `Debug.LogError($"Fail to load file converter default settings. {exception.Message}")` (lines 172-175), `settings` stays `null`; missing → `Debug.LogError($"Default settings not found at path {FileConverterExtension.PathHelpers.DefaultSettingsFilePath}. You should try to reinstall the application.")` (lines 177-180). `SettingsService.Settings == null` → same error **0x04 + shutdown** path as above (`Application.xaml.cs:389-393`).
  * In `PostInstallationInitialization`: corrupt → `Debug.LogError($"Fail to load file converter default settings. {exception.Message}")` and `return false` (lines 50-58); missing → `Debug.LogError($"Default settings not found at path {FileConverterExtension.PathHelpers.DefaultSettingsFilePath}. You should try to reinstall the application.")` and `return false` (lines 60-64). Caller `Application.xaml.cs:266-269` logs `Debug.LogError(errorCode: 0x0F, "Failed to execute post install initialization.")`, then shuts down either way (line 271). Exit code of the process = `Debug.FirstErrorCode` (`Application.xaml.cs:81`), so the MSI custom action (`Product.wxs:19`, `Return="check"`) fails the install with error 0x0F.
* **`RevertSettings`** (`Services/SettingsService.cs:112-116`) simply re-runs `Load()` (used when closing the Settings window without saving, `ViewModels/SettingsViewModel.cs:460-467`).
* First normal run **without** a prior `--post-install-init` never writes `Settings.user.xml` — `Load` returns the in-memory default settings; the file appears only after an explicit Save or a post-install init.

---

## 2. XML SCHEMA v4 — EXACT STRUCTURE

### 2.1 Serialization machinery (`XmlHelpers`)

Two classes with the same name exist (duplication gotcha, see § 5.7):

* `Application/FileConverterExtension/XmlHelpers.cs` — the real implementation.
  * `LoadFromFile<T>(string root, string path, out T deserializedObject)` (lines 12-39): throws `ArgumentNullException` for empty path (14-17); builds `XmlRootAttribute { ElementName = root }` (19-22) and `new XmlSerializer(typeof(T), xmlRoot)` (24) — this **overrides the document root element name** to the caller-provided string regardless of the type's own `[XmlRoot]`. Reading uses `StreamReader(path)` (26) with `XmlReaderSettings { IgnoreWhitespace = true, IgnoreComments = true }` (28-32). Exceptions propagate to the caller.
  * `SaveToFile<T>(string root, string path, T objectToSerialize)` (lines 41-73): `ArgumentNullException` on empty path (43-46) or null object (48-51); same root override (53-58); writes through `StreamWriter(path)` (60) with `XmlWriterSettings { Indent = true, IndentChars = "    " }` (62-66) — **4-space indentation**, XML declaration emitted (XmlWriter default `OmitXmlDeclaration=false`, default encoding utf-8). `XmlSerializer` never emits CDATA; special characters inside attribute values are character-escaped (`&quot;` for `"`, as seen throughout `Settings.default.xml`). No `XmlSerializerNamespaces` override is passed, so the standard `xmlns:xsd="http://www.w3.org/2001/XMLSchema"` and `xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"` declarations appear on the root element.
* `Application/FileConverter/XmlHelpers.cs` — thin app wrapper (lines 7-27):
  * `LoadFromFile` delegates to the extension implementation, then if the result implements the project's own `IXmlSerializable` interface (`IXmlSerializable.cs:5-8`, a single method `void OnDeserializationComplete()` — *not* `System.Xml.Serialization.IXmlSerializable`) it calls `OnDeserializationComplete()` (lines 11-14).
  * `SaveToFile` delegates and **catches all exceptions**, logging `Diagnostics.Debug.LogError("Fail to save asset of type '" + typeof(T) + "'. The following exception was raised:\n " + exception.Message)` (lines 17-27). Callers therefore never see save failures except in the log.
* `Settings` and `ConversionPreset` implement `IXmlSerializable` via declarative `XmlSerializer` attributes only — there is **no custom `ReadXml`/`WriteXml`** anywhere in these classes; `OnDeserializationComplete` is the entire custom hook (§ 2.2, § 3.4). `Registry` and `PresetReference` do not implement it.

Root-name overrides actually used:

| Caller | `root` argument | Type `T` | Reference |
|---|---|---|---|
| load user/default settings (app) | `"Settings"` | `Settings` | `Services/SettingsService.cs:52, 72, 128, 169` |
| save user settings (app) | `"Settings"` | `Settings` | `Services/SettingsService.cs:196` |
| load preset cache (extension) | `"Settings"` | `PresetReference[]` | `FileConverterExtension/FileConverterExtension.cs:252, 263` |
| registry store | `"Registry"` | `Registry` | `Registry.cs:142, 162` |
| preset import/export files | `"Presets"` | `List<ConversionPreset>` | `ViewModels/SettingsViewModel.cs:616, 679` |
| upgrade manifest | `"Version"` | `UpgradeVersionDescription` | `Services/UpgradeService.cs:173-178` |

### 2.2 `<Settings>` document grammar (schema v4)

```xml
<?xml version="1.0" encoding="utf-8"?>
<Settings xmlns:xsd="http://www.w3.org/2001/XMLSchema"
          xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"
          SerializationVersion="4">
    <!-- any order, all optional: ApplicationLanguageName,
         ExitApplicationWhenConversionsFinished,
         DurationBetweenEndOfConversionsAndApplicationExit,
         MaximumNumberOfSimultaneousConversions,
         CheckUpgradeAtStartup,
         CopyFilesInClipboardAfterConversion,
         HardwareAccelerationMode -->
    <ConversionPreset Name="To Mkv" OutputType="Mkv" IsDefaultSettings="true">
        <InputTypes>mkv</InputTypes>                  <!-- repeated -->
        <InputPostConversionAction>None</InputPostConversionAction>
        <Settings Key="VideoQuality" Value="30" />    <!-- repeated -->
        <OutputFileNameTemplate>(p)(f)</OutputFileNameTemplate>
    </ConversionPreset>
</Settings>
```

Root `<Settings>` attributes:

| Attribute | C# property | Type | Required | Line ref (Settings.cs) |
|---|---|---|---|---|
| `SerializationVersion` | `SerializationVersion` (`[XmlAttribute]`) | `int`, C# initializer = `Version` = 4 | optional on read (missing → 0 → triggers migration path); written always | `Settings.cs:61-66`, const `Settings.cs:16` |
| `xmlns:xsd` / `xmlns:xsi` | — | emitted by XmlSerializer | present in all real files | `Settings.default.xml:2` |

Direct child elements (element name ⇄ property; `[XmlIgnore]` members shown for completeness of the data model):

| Element | Type | Required? | Default when absent | C# property / notes | Line ref (Settings.cs) |
|---|---|---|---|---|---|
| `ApplicationLanguageName` | string element text | no | empty ⇒ `ApplicationLanguage = null` ⇒ auto-detect | `[XmlElement]`; setter maps `""`/null → null, else `CultureInfo.GetCultureInfo(value)`; getter returns `CultureInfo.Name` or `string.Empty`. The backing `ApplicationLanguage` (`CultureInfo`) is `[XmlIgnore]`; its setter also sets `Thread.CurrentThread.CurrentCulture/CurrentUICulture` | 94-117 (XmlElement), 68-92 (ignored) |
| `ExitApplicationWhenConversionsFinished` | bool | no | `false` (field initializer line 18) | `[XmlElement]` | 134-147 |
| `DurationBetweenEndOfConversionsAndApplicationExit` | float (invariant) | no | `3f` (field initializer line 19); **clamped to [0,10]** at `OnDeserializationComplete` (line 242: `System.Math.Max(0, System.Math.Min(10, this.DurationBetweenEndOfConversionsAndApplicationExit))`) | `[XmlElement]` | 149-162 |
| `MaximumNumberOfSimultaneousConversions` | int | no | `0` (field line 23) | `[XmlElement]` | 164-177 |
| `ConversionPreset` (repeated) | see § 2.3 | no (0..n) | none | `[XmlElement("ConversionPreset")] public ConversionPreset[] SerializableConversionPresets` — getter projects `ConversionPresets.ToArray()`; **setter APPENDS each array item to the existing `ObservableCollection`** (does not replace) | 179-194; collection property `[XmlIgnore]` at 119-132 |
| `CheckUpgradeAtStartup` | bool | no | `true` (field line 21) | `[XmlElement]` | 196-209 |
| `CopyFilesInClipboardAfterConversion` | bool | no | `false` (field line 24) | `[XmlElement]` | 211-224 |
| `HardwareAccelerationMode` | enum text `Off`\|`CUDA`\|`AMF` | no | `Off` (field line 25) | `[XmlElement]`; enum defined `Helpers.cs:355-360` | 226-239 |
| `ConversionPresets` (runtime) | ObservableCollection — not serialized | — | — | `[XmlIgnore]` | 119-132 |

`OnDeserializationComplete` (`Settings.cs:240-277`): clamps duration (242); calls `ConversionPreset.OnDeserializationComplete` for each preset (244-247); if `ApplicationLanguage == null`, picks the first `Helpers.GetSupportedCultures()` culture equal to `Thread.CurrentThread.CurrentUICulture`, else one equal to its `.Parent` (252-265); otherwise logs `Can't find supported culture info for culture {currentUICulture}. Fallback to default culture.` and uses `CultureInfo.GetCultureInfo("en")` (271-275). `GetSupportedCultures` = cultures having a `Languages\<culture-name>` satellite folder next to the exe (`Helpers.cs:174-190`).

**Element read order**: `XmlSerializer` matches child elements by name, order-insensitive — the hand-written `Settings.default.xml` places `MaximumNumberOfSimultaneousConversions` first and app-level booleans last (`Settings.default.xml:3, 2115-2116`), while machine-written files emit properties in declaration order (`ApplicationLanguageName`, `ExitApplicationWhenConversionsFinished`, `DurationBetweenEndOfConversionsAndApplicationExit`, `MaximumNumberOfSimultaneousConversions`, `ConversionPreset`*, `CheckUpgradeAtStartup`, `CopyFilesInClipboardAfterConversion`, `HardwareAccelerationMode`). A Go parser must be order-insensitive like the C# reader; a writer may choose either order (the legacy app reads both).

Booleans serialize as lowercase `true`/`false`; enums serialize as the exact member name (case-sensitive on read).

### 2.3 `<ConversionPreset>` grammar

Class `ConversionPreset` (`ConversionPreset/ConversionPreset.cs:14-625`), `[XmlRoot][XmlType]`, implements `IXmlSerializable` (hook at 293-301).

| XML node | Kind | C# member | Type | Required | Notes / line refs (ConversionPreset.cs) |
|---|---|---|---|---|---|
| `Name` | **attribute** | `FullName` `[XmlAttribute("Name")]` | string | written always; on read, absent ⇒ keeps ctor value `"New preset"` (`Properties/Resources.resx:433-435`) | Get: `ParentFoldersNames` joined with `/` then `/`-terminated, plus `shortName` (71-85). Set: split on `/`; last part → `ShortName`; the rest → `ParentFoldersNames` via `Array.Resize`; if the split produced 0 parts (unreachable for non-null input) log "Invalid full name." and `ShortName = value` (89-101). `/` is therefore the folder separator. Ctor `ConversionPreset()` sets `FullName = Properties.Resources.DefaultPresetName` (26-29). |
| `OutputType` | **attribute** | `OutputType` `[XmlAttribute]` | enum `OutputType` | written always | Setter (128-134): stores value, calls `InitializeDefaultSettings(outputType)` (**wipes then seeds the settings dict**, 411-556) then `CoerceInputTypes()` (392-409). Enum members: `None, Aac, Avi, Avif, Flac, Gif, Ico, Jpg, Mkv, Mp3, Mp4, Ogg, Ogv, Pdf, Png, Wav, Webm, Webp` (`OutputType.cs:5-26`). Unknown text or `None` on read → `InvalidOperationException` from the serializer (and `InitializeDefaultSettings` throws `System.Exception("Missing default settings for type None")` for `None`, line 551-552). |
| `IsDefaultSettings` | **attribute** | `IsDefaultSettings` `[XmlAttribute]` | bool | written always (`true`/`false`) | Auto-property 137-142. Semantics: the preset originates from the shipped default catalog; consumed only in `PostInstallationInitialization` removal pass (`Services/SettingsService.cs:89-99`). **There is no `IsExternalPreset` attribute in v2.2.0** (exhaustive grep found zero occurrences). |
| `InputTypes` (repeated) | **child elements** (one per extension, text content) | `InputTypes` `[XmlElement] public List<string>` | list of lowercase extension strings (no dot) | absent ⇒ `null` list | Setter lowercases each entry with `ToLowerInvariant()` (152-162); `[OnPropertyChanged]`-style notifications irrelevant to data. `AddInputType` de-duplicates (303-312), `RemoveInputType` (314-320). |
| `InputPostConversionAction` | **child element** (single, enum text) | `InputPostConversionAction` `[XmlElement]` | enum `None` \| `MoveInArchiveFolder` \| `Delete` (`InputPostConversionAction.cs:5-10`) | absent ⇒ `None` (field 22, default) | 164-177. Every preset in `Settings.default.xml` serializes `<InputPostConversionAction>None</InputPostConversionAction>` explicitly. Runtime meaning (doc 01): after success, move input into `<input folder>\Conversion Archives\` (name from `Properties.Resources.ConversionArchives` = "Conversion Archives", `Resources.resx:439-441`; folder creation + `GenerateUniquePath` + `File.Move` in `ConversionJobs/ConversionJob.cs:428-440`) or delete input (`ConversionJob.cs:442-445`). Archive name exposed as `[XmlIgnore] ConversionArchiveFolderName` (238-245). |
| `Settings` (repeated) | **child elements** `<Settings Key="k" Value="v" />` | `XmlSerializableSettings` `[XmlElement("Settings")] public ConversionSetting[]` | array of struct `ConversionSetting` | 0..n; absent ⇒ only code-seeded defaults remain | Property 179-221; struct 580-601 with both members `[XmlAttribute]` (`Key` 588-593, `Value` 595-600). Read-side compatibility renames: `Key=="Bitrate"` → stored as `AudioBitrate` (201-206); `Key=="Encoding"` → stored as `AudioEncodingMode` (208-212). Each pair goes through `SetSettingsValue` (327-352) which **silently drops keys not relevant to the current `OutputType`** (339-342) and throws `ArgumentNullException` on null/empty key or null value (329-337). Write side: projects dictionary entries in `Dictionary` insertion order. |
| `OutputFileNameTemplate` | **child element** (single, text) | `OutputFileNameTemplate` `[XmlElement] public string` | template string, see § 5 | absent ⇒ whatever ctor set: `"(p)(f)"` (field set in ctor with args, line 39); parameterless ctor leaves it `null` (26-29) | 223-236. |
| `ShortName` | — not serialized — | `[XmlIgnore]` string | | derived from `Name` (104-114) | |
| `ParentFoldersNames` | — not serialized — | `[XmlIgnore]` string[] | | derived from `Name` (116-121) | |
| `Settings` (runtime dict) | — not serialized — | `[XmlIgnore] public IConversionSettings Settings` | `ConversionSettings` = `Dictionary<string,string>` (`ConversionPreset/ConversionSettings.cs:7-9`) | | 247-273. Setter **merges** any assigned `IConversionSettings`: add-if-missing / overwrite-if-present (259-269). `IConversionSettings : IReadOnlyDictionary<string,string>` (`ConversionPreset/IConversionSettings.cs:7-9`). `ConversionSettingsOverride` struct (`ConversionPreset/ConversionSettingsOverride.cs:8-77`) is a single-key `IConversionSettings` view used by the engine (doc 01) — `Count==1`, indexer throws `KeyNotFoundException` for other keys (37-48), `TryGetValue` only for its key (60-71). |

### 2.4 Settings-key universe (`ConversionSettingKeys`)

Declared constants (`ConversionPreset.cs:603-623`): `AudioEncodingMode`, `AudioBitrate`, `AudioChannelCount`, `ImageQuality`, `ImageScale`, `ImageRotation`, `ImageClampSizePowerOf2`, `ImageMaximumSize`, `VideoQuality`, `VideoEncodingSpeed`, `VideoScale`, `VideoRotation`, `VideoFramesPerSecond`, `FFMPEGCustomCommand`, `EnableAudio`, `EnableVideo`, `EnableFFMPEGCustomCommand`.

Which keys are *relevant* (i.e., survive `SetSettingsValue`/`Clean()`) is fixed by `InitializeDefaultSettings` per `OutputType` (`ConversionPreset.cs:411-556`). The seeded keys **and their in-code default values** (`InitializeSettingsValue(key, value, force)` 558-578 — `force=true` overwrites, otherwise first-write-wins; note `this.settings.Clear()` at 413 runs first, so force only matters for ordering):

| OutputType | Seeded keys = defaults (in code order) | Line refs |
|---|---|---|
| `Aac` | AudioBitrate="128"; AudioChannelCount="0"; EnableFFMPEGCustomCommand="False"; FFMPEGCustomCommand="" | 418-423 |
| `Flac` | AudioChannelCount="0"; EnableFFMPEGCustomCommand="False"; FFMPEGCustomCommand="" | 425-429 |
| `Ogg` | AudioBitrate="160"; AudioChannelCount="0"; EnableFFMPEGCustomCommand="False"; FFMPEGCustomCommand="" | 431-436 |
| `Mp3` | AudioEncodingMode="Mp3VBR" (force, `EncodingMode.Mp3VBR.ToString()`); AudioBitrate="190"; AudioChannelCount="0"; EnableFFMPEGCustomCommand="False"; FFMPEGCustomCommand="" | 438-444 |
| `Wav` | AudioEncodingMode="Wav16" (force); AudioChannelCount="0"; EnableFFMPEGCustomCommand="False"; FFMPEGCustomCommand="" | 446-451 |
| `Avi` | EnableAudio="True"; VideoQuality="20"; VideoScale="1"; VideoRotation="0"; AudioBitrate="190"; EnableFFMPEGCustomCommand="False"; FFMPEGCustomCommand="" | 454-462 |
| `Mkv` | EnableAudio="True"; VideoQuality="28"; VideoEncodingSpeed="Medium"; VideoScale="1"; VideoRotation="0"; AudioBitrate="128"; EnableFFMPEGCustomCommand="False"; FFMPEGCustomCommand="" | 464-473 |
| `Mp4` | EnableAudio="True"; VideoQuality="28"; VideoEncodingSpeed="Medium"; VideoScale="1"; VideoRotation="0"; AudioBitrate="128"; EnableFFMPEGCustomCommand="False"; FFMPEGCustomCommand="" | 475-484 |
| `Ogv` | EnableAudio="True"; VideoQuality="7"; VideoScale="1"; VideoRotation="0"; AudioBitrate="160"; EnableFFMPEGCustomCommand="False"; FFMPEGCustomCommand="" | 486-494 |
| `Webm` | EnableAudio="True"; AudioBitrate="160"; VideoQuality="40"; VideoScale="1"; VideoRotation="0"; EnableFFMPEGCustomCommand="False"; FFMPEGCustomCommand="" | 496-504 |
| `Avif` | ImageQuality="50"; ImageScale="1"; ImageRotation="0"; ImageClampSizePowerOf2="False"; ImageMaximumSize="0" | 507-513 |
| `Gif` | VideoScale="1"; VideoRotation="0"; VideoFramesPerSecond="15" | 515-519 |
| `Png` | ImageScale="1"; ImageRotation="0"; ImageClampSizePowerOf2="False"; ImageMaximumSize="0" | 521-526 |
| `Jpg` | ImageQuality="90"; ImageScale="1"; ImageRotation="0"; ImageClampSizePowerOf2="False"; ImageMaximumSize="0" | 528-534 |
| `Webp` | ImageQuality="40"; ImageScale="1"; ImageRotation="0"; ImageClampSizePowerOf2="False"; ImageMaximumSize="0" | 536-542 |
| `Ico` | *(none — empty dictionary)* | 544-545 |
| `Pdf` | *(none — empty dictionary)* | 547-549 |
| `None` / anything else | `throw new System.Exception("Missing default settings for type " + outputType)` | 551-552 |

Consequences the Go port must reproduce:
* Because XML attributes deserialize before child elements, the seeded defaults exist **before** `<Settings>` children are applied, and XML values overwrite seeded ones. Where they differ (rows 1/29/37: Mkv 28→30 and 128→155; rows 2/30/38: Mp4 28→30 and 128→155; row 26: Jpg 90→40; rows 6/33/41: Avi 20→27; rows 5/32/40: Ogv 7→8; every other row matches the code table exactly) the **XML wins**.
* `EnableVideo` is a declared key that is **never seeded** by `InitializeDefaultSettings` → any `EnableVideo` in a file is silently dropped; same for any key not in the table above for that type (e.g. `AudioBitrate` on `Wav`/`Flac`, `AudioEncodingMode` on `Aac`/`Ogg`/`Flac`, `VideoEncodingSpeed` on `Avi`/`Ogv`/`Webm`, `FFMPEGCustomCommand`/`EnableFFMPEGCustomCommand` on `Gif`/`Ico`/`Pdf`, all `Image*` on video/audio types).
* `Clean()` (`ConversionPreset.cs:275-291`): removes every dictionary key for which `IsRelevantSetting` is false (`IsRelevantSetting` = key exists in the seeded dictionary, 387-390). `Settings.Clean()` applies it to every preset (`Settings.cs:32-38`) and is called at the start of every `Save` (`Services/SettingsService.cs:193`) — i.e., **stripping happens on every write**, not only via the `Clean` API.
* `OnDeserializationComplete` per preset (293-301): lowercases all `InputTypes` again, then `CoerceInputTypes()` (392-409) removes any input type whose category (via `Helpers.GetExtensionCategory`, `Helpers.cs:29-108`) is incompatible with the preset's `OutputType` (compatibility matrix `Helpers.cs:192-232`: audio outputs accept Audio+Video; video outputs accept Video+AnimatedImage; image outputs (Avif/Ico/Jpg/Png/Webp) accept Image+Document+AnimatedImage; Gif accepts Image+Video+AnimatedImage; Pdf accepts Image+Document; unknown (`Misc`) is always accepted; default `false`). The full category map: Audio = aac,aiff,ape,cda,flac,mp3,m4a,m4b,oga,ogg,opus,wav,wma (Helpers.cs:33-46); Video = 3gp,3gpp,avi,bik,flv,m4v,mp4,mpg,mpeg,mov,mkv,ogv,rm,ts,vob,webm,wmv (48-65); Image = arw,avif,bmp,cr2,dds,dng,exr,heic,ico,jfif,jpg,jpeg,nef,png,psd,raf,tga,tif,tiff,svg,xcf,webp (67-89); AnimatedImage = gif (91-92); Document = pdf,doc,docx,ppt,pptx,odp,ods,odt,xls,xlsx (94-104); everything else Misc (107), category name constants `Helpers.cs:345-353` ("Audio","Video","Image","Animated Image","Document","Misc").

Value parsing at use time: `GetSettingsValue<T>` (369-385): `Enum.Parse` for enums (case-sensitive), `Convert.ChangeType(settingsValue, type, NumberFormatInfo.InvariantInfo)` otherwise; `null` → `default(T)`. `VideoEncodingSpeed` members: `UltraFast, SuperFast, VeryFast, Faster, Fast, Medium, Slow, Slower, VerySlow` (`ConversionJobs/VideoEncodingSpeed.cs:5-16`). `EncodingMode` members: `Wav8, Wav16, Wav24, Wav32, Mp3VBR, Mp3CBR, OggVBR, AacVBR` (`Controls/EncodingMode.cs:5-18`).

### 2.5 `Registry.xml` schema

File written with root `"Registry"` (`Registry.cs:142`), class `Registry` has no `[XmlRoot]`; structure:

```xml
<Registry xmlns:xsd="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
    <Entry Key="LastUpdateCheckDate">133581172000000000</Entry>
    <Entry Key="ImportInitialFolder">C:\Users\me\Documents</Entry>
</Registry>
```

| Node | C# | Notes |
|---|---|---|
| `<Entry>` element (repeated) | `[XmlElement("Entry")] public Entry[] SerializableEntries` | getter skips entries with `null` value (31-34); setter skips `null` keys (54-57) and **ignores duplicate keys keeping the FIRST occurrence**, logging `Diagnostics.Debug.Log($"Ignore registry entry {entry.Key}.")` (59-63) — merge order = document order. |
| `Key` attribute | `Entry.Key` `[XmlAttribute]` | struct `[XmlRoot("Entry")]` (`Registry.cs:176-198`) |
| element text | `Entry.Value` `[XmlText]` | values are plain text; typed access via `System.Convert.ChangeType` |

API & lifecycle: `Registry.GetValue<T>(key, defaultValue)` (93-113) — missing key or conversion failure → default (conversion errors logged as `$"Can't convert registry value: {exception.Message}."`); `SetValue<T>` (115-133) — creates the key with `null` first if absent (119-122), stores `ChangeType(value,string)`. `Load` (150-174): file missing → fresh empty instance; parse error → log `$"Fail to load registry. {exception.Message}"` plus every unwrapped inner exception (164-173) and start empty (**no auto-delete here**, unlike settings). Keys in use: `LastUpdateCheckDate` — stored as `DateTime.Now.ToFileTime()` string by `UpgradeService.CheckForUpgrade` (`Services/UpgradeService.cs:83`), read back with `DateTime.FromFileTime` to rate-limit update checks to once per 24h (`UpgradeService.cs:56-63`); `ImportInitialFolder` — read/written by `SettingsViewModel.ImportDirectoryPath` (`ViewModels/SettingsViewModel.cs:321-343`, fallback `MyDocuments` if missing on disk). **The Registry store is independent of `Settings`; it participates in no settings merge.**

### 2.6 Extension `PresetReference` file format (`ConversionPreset/ConversionPresetReference.cs` — actually `Application/FileConverterExtension/ConversionPresetReference.cs`)

Class `PresetReference`, `[XmlRoot("ConversionPreset")] [XmlType("ConversionPreset")]` (lines 7-9). This is the shell extension's lightweight view of the **same settings files** (there is no separate cache file): deserializing `PresetReference[]` with root override `"Settings"` consumes `<ConversionPreset Name="Folder/Name">` children (Name attribute parsed identically to `ConversionPreset.FullName`: split `/` → `Name` = last segment, `Folders` = preceding segments, lines 17-36) and `<InputTypes>` children (line 38-43, `[XmlElement] string[]`), ignoring everything else (`Name`/`Folders` are `[XmlIgnore]`, 45-57). `XmlSerializer` skips non-matching sibling elements for top-level array types, which is what makes `Settings.user.xml`/`Settings.default.xml` directly loadable by the extension.

### 2.7 Preset import/export XML (`PresetSamples/*.xml`)

Written by `ExportSelectedPreset` (`XmlHelpers.SaveToFile("Presets", filePath, presetsToExport)`, `ViewModels/SettingsViewModel.cs:679`) and read by `ImportPreset` (`XmlHelpers.LoadFromFile("Presets", openFileDialog.FileName, out presetsToImport)`, line 616), both typed as `List<ConversionPreset>`; export forces the `.xml` suffix at lines 668-671 and re-computes folder paths from the UI tree first, 673-677. Differences vs the full settings file:

1. Root element is `<Presets>` and it carries **no** `SerializationVersion` attribute and none of the
   eight app-level elements a `Settings` document may hold (`ApplicationLanguageName`,
   `ExitApplicationWhenConversionsFinished`, `DurationBetweenEndOfConversionsAndApplicationExit`,
   `MaximumNumberOfSimultaneousConversions`, `CheckUpgradeAtStartup`,
   `CopyFilesInClipboardAfterConversion`, `HardwareAccelerationMode` — § 2.2) — only
   `<ConversionPreset>` children are serialized inside it. Machine-confirmed for all three shipped
   samples:
   `PresetSamples/To24fpsMp4.xml:2`, `PresetSamples/To48kSampleRateWav.xml:2`,
   `PresetSamples/ToLowBitrateMp3.xml:2` all open
   `<Presets xmlns:xsd="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">`.
   Consequence for the Go port: an import file is *not* a `Settings` document, so the migrator (§ 4) never
   sees it and `PostInstallationInitialization` never touches it.
2. The `XmlSerializer` root override applies to `Presets` while the array *item* type remains `ConversionPreset`, so element/attribute grammar per preset is **identical** to § 2.3 (same four attributes + four element kinds).
3. Exported/imported presets carry `IsDefaultSettings="false"` (samples: `To24fpsMp4.xml:3`, `To48kSampleRateWav.xml:3`, `ToLowBitrateMp3.xml:3`), since the UI tree only contains user-editable instances; the samples were hand-written with attribute order `OutputType, Name, IsDefaultSettings` and child order variations (`To48kSampleRateWav.xml:3` puts `OutputFileNameTemplate` **before** `InputTypes`; `ToLowBitrateMp3.xml:34-40` puts `InputPostConversionAction` before `Settings` and `OutputFileNameTemplate` last) — legal because reading is order-insensitive, and proof the writer is never the source of these files.
4. Import merges into the live tree by creating missing folder nodes (`SettingsViewModel.cs:618-646`); no version migration runs for imported presets (the preset migrator is only invoked for whole `Settings` documents, § 4).
5. Quoting detail: sample custom commands contain `&quot;` entities exactly like the default file (`To24fpsMp4.xml:26`, `To48kSampleRateWav.xml:39`, `ToLowBitrateMp3.xml:39`) — no CDATA anywhere in any format.

### 2.8 `version.xml` schema (upgrade manifest, for completeness of versioned XML)

```xml
<Version>
    <Latest Major="2" Minor="2" Patch="0"/>
    <URL>https://github.com/Tichau/FileConverter/releases/download/v2.2/FileConverter-2.2-x64-setup.msi</URL>
</Version>
```
(`version.xml:1-5`; x86 variant pins `Major="1" Minor="2" Patch="3"` + v1.2.3 URL, `version (x86).xml:1-5`.) Parsing: root override `"Version"` → `UpgradeVersionDescription` with `[XmlElement("Latest")] Version LatestVersion` and `[XmlElement("URL")] string InstallerURL` (`Services/UpgradeVersionDescription.cs:16-28`). `Version` is a struct with three `[XmlAttribute]` int fields `Major, Minor, Patch`; `ToString()` omits `.Patch` when 0 (`Version.cs:9-16, 48-56`); comparison is lexicographic Major→Minor→Patch (`Version.cs:75-90`); operators `== != < <= > >=` (`Version.cs:18-46`); `GetHashCode` falls through to `base.GetHashCode()` (struct default — a legacy quirk, `Version.cs:70-73`). Freshness check compares `LatestVersion <= ApplicationVersion` → no upgrade (`Services/UpgradeService.cs:85-88`).

---

## 3. COMPLETE DEFAULT PRESET CATALOG

### 3.1 Totals and provenance

Source: `Application/FileConverter/Settings.default.xml` (2,117 lines, root `<Settings xmlns:xsd="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" SerializationVersion="4">` at line 2).
**Total `<ConversionPreset>` elements: 76** (verified by exhaustive parse — file-order rows 1-76 below, every element start line matches the grep count).
App-level elements in the same file: `MaximumNumberOfSimultaneousConversions = 2` (line 3), `CheckUpgradeAtStartup = true` (line 2115), `CopyFilesInClipboardAfterConversion = false` (line 2116). Absent app-level elements take their C# defaults (§ 2.2).

### 3.2 The 76-row catalog

Notation: `InputTypes` are listed **in file order** (all lowercase in the source). `Settings` are listed in file order as `Key=Value`; `""` denotes empty string value; `&quot;` entities in the XML are shown decoded as `"`. `PostAction` = `InputPostConversionAction`. **All 76 presets have `PostAction=None` and `IsDefaultSettings=true`** (attributes at each preset's opening tag). "Template" = `OutputFileNameTemplate`. The `\` in the DVD/CDA templates is a literal backslash path separator inside the template string.

| # | Name (`FullName`) | OutputType | XML lines | InputTypes | Template | PostAction | Settings (every Key=Value) |
|---|---|---|---|---|---|---|---|
| 1 | To Mkv | Mkv | 4-32 | 3gp, avi, bik, flv, m4v, mkv, mov, mp4, mpeg, ogv, webm, wmv, gif, 3gpp, mpg, rm, ts | (p)(f) | None | EnableAudio=True; VideoQuality=30; VideoEncodingSpeed=Medium; VideoScale=1; VideoRotation=0; AudioBitrate=155; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 2 | To Mp4 | Mp4 | 33-61 | gif, 3gp, 3gpp, avi, bik, flv, m4v, mkv, mov, mp4, mpg, mpeg, ogv, rm, ts, webm, wmv | (p)(f) | None | EnableAudio=True; VideoQuality=30; VideoEncodingSpeed=Medium; VideoScale=1; VideoRotation=0; AudioBitrate=155; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 3 | To Mp4 (low quality) | Mp4 | 62-90 | gif, 3gp, 3gpp, avi, bik, flv, m4v, mkv, mov, mp4, mpg, mpeg, ogv, rm, ts, webm, wmv | (p)(f) | None | EnableAudio=True; VideoQuality=20; VideoEncodingSpeed=Medium; VideoScale=1; VideoRotation=0; AudioBitrate=96; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 4 | To Webm | Webm | 91-118 | gif, 3gp, 3gpp, avi, bik, flv, m4v, mkv, mov, mp4, mpg, mpeg, ogv, rm, ts, webm, wmv | (p)(f) | None | EnableAudio=True; AudioBitrate=160; VideoQuality=40; VideoScale=1; VideoRotation=0; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 5 | To Ogv | Ogv | 119-146 | gif, 3gp, 3gpp, avi, bik, flv, m4v, mkv, mov, mp4, mpg, mpeg, ogv, rm, ts, webm, wmv | (p)(f) | None | EnableAudio=True; VideoQuality=8; VideoScale=1; VideoRotation=0; AudioBitrate=160; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 6 | To Avi | Avi | 147-174 | gif, 3gp, 3gpp, avi, bik, flv, m4v, mkv, mov, mp4, mpg, mpeg, ogv, rm, ts, webm, wmv | (p)(f) | None | EnableAudio=True; VideoQuality=27; VideoScale=1; VideoRotation=0; AudioBitrate=190; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 7 | To Gif | Gif | 175-219 | xcf, gif, 3gp, 3gpp, avi, bik, flv, m4v, mkv, mov, mp4, mpg, mpeg, ogv, rm, ts, webm, wmv, arw, bmp, cr2, dds, dng, exr, heic, ico, jfif, jpg, jpeg, nef, png, psd, raf, svg, tga, tif, tiff, webp | (p)(f) | None | VideoScale=1; VideoRotation=0; VideoFramesPerSecond=15 |
| 8 | To Gif (low quality) | Gif | 220-264 | xcf, gif, 3gp, 3gpp, avi, bik, flv, m4v, mkv, mov, mp4, mpg, mpeg, ogv, rm, ts, webm, wmv, arw, bmp, cr2, dds, dng, exr, heic, ico, jfif, jpg, jpeg, nef, png, psd, raf, svg, tga, tif, tiff, webp | (p)(f) | None | VideoScale=0.75; VideoRotation=0; VideoFramesPerSecond=10 |
| 9 | To Ogg | Ogg | 265-300 | 3gp, 3gpp, avi, bik, flv, m4v, mkv, mov, mp4, mpg, mpeg, ogv, rm, ts, webm, wmv, aac, aiff, ape, flac, m4a, m4b, mp3, oga, ogg, opus, wav, wma | (p)(f) | None | AudioBitrate=160; AudioChannelCount=0; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 10 | To Flac | Flac | 301-312 | wav, ape, wma, aiff, flac | (p)(f) | None | AudioChannelCount=0; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 11 | To Wav | Wav | 313-348 | aac, aiff, ape, flac, m4a, mp3, ogg, wma, oga, 3gp, 3gpp, avi, bik, flv, m4v, mkv, mov, mp4, mpg, mpeg, ogv, rm, ts, webm, wmv, m4b, opus, wav | (p)(f) | None | AudioEncodingMode=Wav16; AudioChannelCount=0; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 12 | To Mp3 | Mp3 | 349-385 | aac, aiff, ape, flac, m4a, ogg, wma, wav, oga, 3gp, 3gpp, avi, bik, flv, m4v, mkv, mov, mp4, mpg, mpeg, ogv, rm, ts, webm, wmv, m4b, mp3, opus | (p)(f) | None | AudioEncodingMode=Mp3VBR; AudioBitrate=190; AudioChannelCount=0; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 13 | To Aac | Aac | 386-421 | 3gp, 3gpp, avi, bik, flv, m4v, mkv, mov, mp4, mpg, mpeg, ogv, rm, ts, webm, wmv, aac, aiff, ape, flac, m4a, m4b, mp3, oga, ogg, opus, wav, wma | (p)(f) | None | AudioBitrate=128; AudioChannelCount=0; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 14 | Extract DVD to Mp4 | Mp4 | 422-434 | vob | (p:v)DVD Extraction\(f) | None | EnableAudio=True; VideoQuality=30; VideoEncodingSpeed=Medium; VideoScale=1; VideoRotation=0; AudioBitrate=155; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 15 | Extract DVD to Mkv | Mkv | 435-447 | vob | (p:v)DVD Extraction\(f) | None | EnableAudio=True; VideoQuality=30; VideoEncodingSpeed=Medium; VideoScale=1; VideoRotation=0; AudioBitrate=155; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 16 | Extract DVD to Flac | Flac | 448-455 | vob | (p:m)DVD Extraction\(f) | None | AudioChannelCount=0; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 17 | Extract DVD to Ogg | Ogg | 456-464 | vob | (p:m)DVD Extraction\(f) | None | AudioBitrate=192; AudioChannelCount=0; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 18 | Extract DVD to Mp3 | Mp3 | 465-474 | vob | (p:m)DVD Extraction\(f) | None | AudioEncodingMode=Mp3VBR; AudioBitrate=225; AudioChannelCount=0; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 19 | Extract CDA to Flac | Flac | 475-482 | cda | (p:m)CDA Extraction\(f) | None | AudioChannelCount=0; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 20 | Extract CDA to Ogg | Ogg | 483-491 | cda | (p:m)CDA Extraction\(f) | None | AudioBitrate=192; AudioChannelCount=0; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 21 | Extract CDA to Mp3 | Mp3 | 492-501 | cda | (p:m)CDA Extraction\(f) | None | AudioEncodingMode=Mp3VBR; AudioBitrate=225; AudioChannelCount=0; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 22 | To Png | Png | 502-531 | xcf, arw, avif, bmp, cr2, dds, dng, exr, heic, ico, jfif, jpg, jpeg, nef, png, psd, raf, svg, tga, tif, tiff, webp | (p)(f) | None | ImageScale=1; ImageRotation=0; ImageClampSizePowerOf2=False; ImageMaximumSize=0 |
| 23 | To Png (paged) | Png | 532-550 | xcf, doc, docx, odp, ods, odt, pdf, ppt, pptx, xls, xlsx | (p)(f) (n:i) of (n:c) | None | ImageScale=1; ImageRotation=0; ImageClampSizePowerOf2=False; ImageMaximumSize=0 |
| 24 | To Webp | Webp | 551-581 | xcf, arw, avif, bmp, cr2, dds, dng, exr, heic, ico, jfif, jpg, jpeg, nef, png, psd, raf, svg, tga, tif, tiff, webp | (p)(f) | None | ImageQuality=40; ImageScale=1; ImageRotation=0; ImageClampSizePowerOf2=False; ImageMaximumSize=0 |
| 25 | To Avif | Avif | 582-612 | xcf, arw, avif, bmp, cr2, dds, dng, exr, heic, ico, jfif, jpg, jpeg, nef, png, psd, raf, svg, tga, tif, tiff, webp | (p)(f) | None | ImageQuality=50; ImageScale=1; ImageRotation=0; ImageClampSizePowerOf2=False; ImageMaximumSize=0 |
| 26 | To Jpg | Jpg | 613-643 | xcf, arw, avif, bmp, cr2, dds, dng, exr, heic, ico, jfif, jpg, jpeg, nef, png, psd, raf, svg, tga, tif, tiff, webp | (p)(f) | None | ImageQuality=40; ImageScale=1; ImageRotation=0; ImageClampSizePowerOf2=False; ImageMaximumSize=0 |
| 27 | To Ico | Ico | 644-668 | xcf, arw, bmp, cr2, dds, dng, exr, heic, ico, jfif, jpg, jpeg, nef, png, psd, raf, svg, tga, tif, tiff, webp | (p)(f) | None | *(no `<Settings>` elements)* |
| 28 | To Pdf | Pdf | 669-702 | xcf, doc, docx, odp, ods, odt, ppt, pptx, xls, xlsx, arw, bmp, cr2, dds, dng, exr, heic, ico, jfif, jpg, jpeg, nef, png, psd, raf, svg, tga, tif, tiff, webp | (p)(f) | None | *(no `<Settings>` elements)* |
| 29 | Scale 75%/To Mkv | Mkv | 703-731 | gif, 3gp, 3gpp, avi, bik, flv, m4v, mkv, mov, mp4, mpg, mpeg, ogv, rm, ts, webm, wmv | (p)(f) | None | EnableAudio=True; VideoQuality=30; VideoEncodingSpeed=Medium; VideoScale=0.75; VideoRotation=0; AudioBitrate=155; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 30 | Scale 75%/To Mp4 | Mp4 | 732-760 | gif, 3gp, 3gpp, avi, bik, flv, m4v, mkv, mov, mp4, mpg, mpeg, ogv, rm, ts, webm, wmv | (p)(f) | None | EnableAudio=True; VideoQuality=30; VideoEncodingSpeed=Medium; VideoScale=0.75; VideoRotation=0; AudioBitrate=155; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 31 | Scale 75%/To Webm | Webm | 761-788 | gif, 3gp, 3gpp, avi, bik, flv, m4v, mkv, mov, mp4, mpg, mpeg, ogv, rm, ts, webm, wmv | (p)(f) | None | EnableAudio=True; AudioBitrate=160; VideoQuality=40; VideoScale=0.75; VideoRotation=0; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 32 | Scale 75%/To Ogv | Ogv | 789-816 | gif, 3gp, 3gpp, avi, bik, flv, m4v, mkv, mov, mp4, mpg, mpeg, ogv, rm, ts, webm, wmv | (p)(f) | None | EnableAudio=True; VideoQuality=8; VideoScale=0.75; VideoRotation=0; AudioBitrate=160; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 33 | Scale 75%/To Avi | Avi | 817-844 | gif, 3gp, 3gpp, avi, bik, flv, m4v, mkv, mov, mp4, mpg, mpeg, ogv, rm, ts, webm, wmv | (p)(f) | None | EnableAudio=True; VideoQuality=27; VideoScale=0.75; VideoRotation=0; AudioBitrate=190; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 34 | Scale 75%/To Png | Png | 845-873 | xcf, arw, bmp, cr2, dds, dng, exr, heic, ico, jfif, jpg, jpeg, nef, png, psd, raf, svg, tga, tif, tiff, webp | (p)(f)-small | None | ImageScale=0.75; ImageRotation=0; ImageClampSizePowerOf2=False; ImageMaximumSize=0 |
| 35 | Scale 75%/To Webp | Webp | 874-903 | xcf, arw, bmp, cr2, dds, dng, exr, heic, ico, jfif, jpg, jpeg, nef, png, psd, raf, svg, tga, tif, tiff, webp | (p)(f) | None | ImageQuality=40; ImageScale=0.75; ImageRotation=0; ImageClampSizePowerOf2=False; ImageMaximumSize=0 |
| 36 | Scale 75%/To Jpg | Jpg | 904-933 | xcf, arw, bmp, cr2, dds, dng, exr, heic, ico, jfif, jpg, jpeg, nef, png, psd, raf, svg, tga, tif, tiff, webp | (p)(f) | None | ImageQuality=40; ImageScale=0.75; ImageRotation=0; ImageClampSizePowerOf2=False; ImageMaximumSize=0 |
| 37 | Scale 25%/To Mkv | Mkv | 934-962 | 3gp, avi, bik, flv, m4v, mkv, mov, mp4, mpeg, ogv, webm, wmv, gif, 3gpp, mpg, rm, ts | (p)(f) | None | EnableAudio=True; VideoQuality=30; VideoEncodingSpeed=Medium; VideoScale=0.25; VideoRotation=0; AudioBitrate=155; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 38 | Scale 25%/To Mp4 | Mp4 | 963-991 | gif, 3gp, avi, bik, flv, m4v, mkv, mov, mp4, mpeg, ogv, webm, wmv, 3gpp, mpg, rm, ts | (p)(f) | None | EnableAudio=True; VideoQuality=30; VideoEncodingSpeed=Medium; VideoScale=0.25; VideoRotation=0; AudioBitrate=155; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 39 | Scale 25%/To Webm | Webm | 992-1019 | avi, bik, flv, mkv, mov, mp4, 3gp, webm, wmv, m4v, mpeg, ogv, gif, 3gpp, mpg, rm, ts | (p)(f) | None | EnableAudio=True; AudioBitrate=160; VideoQuality=40; VideoScale=0.25; VideoRotation=0; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 40 | Scale 25%/To Ogv | Ogv | 1020-1047 | 3gp, avi, bik, flv, m4v, mkv, mov, mp4, mpeg, ogv, webm, wmv, gif, 3gpp, mpg, rm, ts | (p)(f) | None | EnableAudio=True; VideoQuality=8; VideoScale=0.25; VideoRotation=0; AudioBitrate=160; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 41 | Scale 25%/To Avi | Avi | 1048-1075 | 3gp, avi, bik, flv, m4v, mkv, mov, mp4, mpeg, ogv, webm, wmv, gif, 3gpp, mpg, rm, ts | (p)(f) | None | EnableAudio=True; VideoQuality=27; VideoScale=0.25; VideoRotation=0; AudioBitrate=190; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 42 | Scale 25%/To Png | Png | 1076-1104 | xcf, arw, bmp, cr2, dds, dng, exr, heic, ico, jfif, jpg, jpeg, nef, png, psd, raf, svg, tga, tif, tiff, webp | (p)(f)-small | None | ImageScale=0.25; ImageRotation=0; ImageClampSizePowerOf2=False; ImageMaximumSize=0 |
| 43 | Scale 25%/To Webp | Webp | 1105-1134 | xcf, arw, bmp, cr2, dds, dng, exr, heic, ico, jfif, jpg, jpeg, nef, png, psd, raf, svg, tga, tif, tiff, webp | (p)(f) | None | ImageQuality=40; ImageScale=0.25; ImageRotation=0; ImageClampSizePowerOf2=False; ImageMaximumSize=0 |
| 44 | Scale 25%/To Jpg | Jpg | 1135-1164 | xcf, arw, bmp, cr2, dds, dng, exr, heic, ico, jfif, jpg, jpeg, nef, png, psd, raf, svg, tga, tif, tiff, webp | (p)(f) | None | ImageQuality=40; ImageScale=0.25; ImageRotation=0; ImageClampSizePowerOf2=False; ImageMaximumSize=0 |
| 45 | Scale 720p/To Mkv | Mkv | 1165-1193 | 3gp, avi, bik, flv, m4v, mkv, mov, mp4, mpeg, ogv, webm, wmv, gif, 3gpp, mpg, rm, ts | (p)(f) (720p) | None | EnableAudio=True; VideoQuality=30; VideoEncodingSpeed=Medium; VideoScale=0.25; VideoRotation=0; AudioBitrate=155; EnableFFMPEGCustomCommand=True; FFMPEGCustomCommand=-c:v libx264 -preset medium -crf 21 -c:a aac -qscale:a 1.3 -vf "scale=1280:720,format=yuv420p" |
| 46 | Scale 720p/To Mp4 | Mp4 | 1194-1222 | 3gp, avi, bik, flv, m4v, mkv, mov, mp4, mpeg, ogv, webm, wmv, gif, 3gpp, mpg, rm, ts | (p)(f) (720p) | None | EnableAudio=True; VideoQuality=28; VideoEncodingSpeed=Medium; VideoScale=1; VideoRotation=0; AudioBitrate=128; EnableFFMPEGCustomCommand=True; FFMPEGCustomCommand=-c:v libx264 -preset medium -crf 21 -c:a aac -qscale:a 1.3 -vf "scale=1280:720,format=yuv420p" |
| 47 | Scale 720p/To Webm | Webm | 1223-1250 | 3gp, avi, bik, flv, m4v, mkv, mov, mp4, mpeg, ogv, webm, wmv, gif, 3gpp, mpg, rm, ts | (p)(f) (720p) | None | EnableAudio=True; AudioBitrate=160; VideoQuality=40; VideoScale=1; VideoRotation=0; EnableFFMPEGCustomCommand=True; FFMPEGCustomCommand=-c:v libvpx-vp9 -crf 23 -b:v 0 -c:a libvorbis -qscale:a 5 -vf "scale=1280:720,format=yuv420p" |
| 48 | Scale 720p/To Ogv | Ogv | 1251-1278 | 3gp, avi, bik, flv, m4v, mkv, mov, mp4, mpeg, ogv, webm, wmv, gif, 3gpp, mpg, rm, ts | (p)(f) (720p) | None | EnableAudio=True; VideoQuality=7; VideoScale=1; VideoRotation=0; AudioBitrate=160; EnableFFMPEGCustomCommand=True; FFMPEGCustomCommand=-codec:v libtheora -qscale:v 8 -codec:a libvorbis -qscale:a 5 -vf "scale=1280:720,format=yuv420p" |
| 49 | Scale 720p/To Avi | Avi | 1279-1306 | 3gp, avi, bik, flv, m4v, mkv, mov, mp4, mpeg, ogv, webm, wmv, gif, 3gpp, mpg, rm, ts | (p)(f) (720p) | None | EnableAudio=True; VideoQuality=20; VideoScale=1; VideoRotation=0; AudioBitrate=190; EnableFFMPEGCustomCommand=True; FFMPEGCustomCommand=-c:v mpeg4 -vtag xvid -qscale:v 4 -c:a libmp3lame -qscale:a 2  -id3v2_version 3 -write_id3v1 1 -vf "scale=1280:720,format=yuv420p" |
| 50 | Scale 1080p/To Mkv | Mkv | 1307-1335 | 3gp, avi, bik, flv, m4v, mkv, mov, mp4, mpeg, webm, wmv, gif, 3gpp, mpg, ogv, rm, ts | (p)(f) (1080p) | None | EnableAudio=True; VideoQuality=30; VideoEncodingSpeed=Medium; VideoScale=0.25; VideoRotation=0; AudioBitrate=155; EnableFFMPEGCustomCommand=True; FFMPEGCustomCommand=-c:v libx264 -preset medium -crf 21 -c:a aac -qscale:a 1.3 -vf "scale=1920:1080,format=yuv420p" |
| 51 | Scale 1080p/To Mp4 | Mp4 | 1336-1364 | 3gp, avi, bik, flv, m4v, mkv, mov, mp4, mpeg, ogv, webm, wmv, gif, 3gpp, mpg, rm, ts | (p)(f) (1080p) | None | EnableAudio=True; VideoQuality=28; VideoEncodingSpeed=Medium; VideoScale=1; VideoRotation=0; AudioBitrate=128; EnableFFMPEGCustomCommand=True; FFMPEGCustomCommand=-c:v libx264 -preset medium -crf 21 -c:a aac -qscale:a 1.3 -vf "scale=1920:1080,format=yuv420p" |
| 52 | Scale 1080p/To Webm | Webm | 1365-1392 | 3gp, avi, bik, flv, m4v, mkv, mov, mp4, mpeg, ogv, webm, wmv, gif, 3gpp, mpg, rm, ts | (p)(f) (1080p) | None | EnableAudio=True; AudioBitrate=160; VideoQuality=40; VideoScale=1; VideoRotation=0; EnableFFMPEGCustomCommand=True; FFMPEGCustomCommand=-c:v libvpx-vp9 -crf 23 -b:v 0 -c:a libvorbis -qscale:a 5 -vf "scale=1920:1080,format=yuv420p" |
| 53 | Scale 1080p/To Ogv | Ogv | 1393-1420 | 3gp, avi, bik, flv, m4v, mkv, mov, mp4, mpeg, ogv, webm, wmv, gif, 3gpp, mpg, rm, ts | (p)(f) (1080p) | None | EnableAudio=True; VideoQuality=7; VideoScale=1; VideoRotation=0; AudioBitrate=160; EnableFFMPEGCustomCommand=True; FFMPEGCustomCommand=-codec:v libtheora -qscale:v 8 -codec:a libvorbis -qscale:a 5 -vf "scale=1920:1080,format=yuv420p" |
| 54 | Scale 1080p/To Avi | Avi | 1421-1448 | 3gp, avi, bik, flv, m4v, mkv, mov, mp4, mpeg, ogv, webm, wmv, gif, 3gpp, mpg, rm, ts | (p)(f) (1080p) | None | EnableAudio=True; VideoQuality=20; VideoScale=1; VideoRotation=0; AudioBitrate=190; EnableFFMPEGCustomCommand=True; FFMPEGCustomCommand=-c:v mpeg4 -vtag xvid -qscale:v 4 -c:a libmp3lame -qscale:a 2  -id3v2_version 3 -write_id3v1 1 -vf "scale=1920:1080,format=yuv420p" |
| 55 | Rotate left/To Mkv | Mkv | 1449-1477 | 3gp, avi, bik, flv, m4v, mkv, mov, mp4, mpeg, ogv, webm, wmv, gif, 3gpp, mpg, rm, ts | (p)(f) | None | EnableAudio=True; VideoQuality=30; VideoEncodingSpeed=Medium; VideoScale=1; VideoRotation=90; AudioBitrate=155; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 56 | Rotate left/To Mp4 | Mp4 | 1478-1506 | gif, 3gp, avi, bik, flv, m4v, mkv, mov, mp4, mpeg, ogv, webm, wmv, 3gpp, mpg, rm, ts | (p)(f) | None | EnableAudio=True; VideoQuality=30; VideoEncodingSpeed=Medium; VideoScale=1; VideoRotation=90; AudioBitrate=155; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 57 | Rotate left/To Mp4 (low quality) | Mp4 | 1507-1535 | 3gp, avi, bik, flv, m4v, mkv, mov, mp4, mpeg, ogv, webm, wmv, gif, 3gpp, mpg, rm, ts | (p)(f) | None | EnableAudio=True; VideoQuality=20; VideoEncodingSpeed=Medium; VideoScale=1; VideoRotation=90; AudioBitrate=96; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 58 | Rotate left/To Webm | Webm | 1536-1563 | avi, bik, flv, mkv, mov, mp4, 3gp, webm, wmv, m4v, mpeg, ogv, gif, 3gpp, mpg, rm, ts | (p)(f) | None | EnableAudio=True; AudioBitrate=160; VideoQuality=40; VideoScale=1; VideoRotation=90; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 59 | Rotate left/To Ogv | Ogv | 1564-1591 | 3gp, avi, bik, flv, m4v, mkv, mov, mp4, mpeg, ogv, webm, wmv, gif, 3gpp, mpg, rm, ts | (p)(f) | None | EnableAudio=True; VideoQuality=8; VideoScale=1; VideoRotation=90; AudioBitrate=160; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 60 | Rotate left/To Avi | Avi | 1592-1619 | gif, 3gp, avi, bik, flv, m4v, mkv, mov, mp4, mpeg, ogv, webm, wmv, 3gpp, mpg, rm, ts | (p)(f) | None | EnableAudio=True; VideoQuality=27; VideoScale=1; VideoRotation=90; AudioBitrate=190; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 61 | Rotate left/To Png | Png | 1620-1647 | arw, bmp, cr2, dds, dng, exr, heic, ico, jfif, jpg, jpeg, nef, png, psd, raf, svg, tga, tif, tiff, webp | (p)(f) | None | ImageScale=1; ImageRotation=90; ImageClampSizePowerOf2=False; ImageMaximumSize=0 |
| 62 | Rotate left/To Webp | Webp | 1648-1677 | arw, bmp, cr2, exr, ico, jpg, jpeg, raf, png, psd, svg, tga, tif, tiff, xcf, webp, dng, nef, dds, heic, jfif | (p)(f) | None | ImageQuality=40; ImageScale=1; ImageRotation=90; ImageClampSizePowerOf2=False; ImageMaximumSize=0 |
| 63 | Rotate left/To Jpg | Jpg | 1678-1707 | arw, bmp, cr2, exr, ico, jpg, jpeg, raf, png, psd, svg, tga, tif, tiff, xcf, webp, dng, nef, jfif, heic, dds | (p)(f) | None | ImageQuality=40; ImageScale=1; ImageRotation=90; ImageClampSizePowerOf2=False; ImageMaximumSize=0 |
| 64 | Rotate right/To Mkv | Mkv | 1708-1736 | 3gp, avi, bik, flv, m4v, mkv, mov, mp4, mpeg, ogv, webm, wmv, gif, 3gpp, mpg, rm, ts | (p)(f) | None | EnableAudio=True; VideoQuality=30; VideoEncodingSpeed=Medium; VideoScale=1; VideoRotation=270; AudioBitrate=155; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 65 | Rotate right/To Mp4 | Mp4 | 1737-1765 | avi, bik, flv, mkv, mov, mp4, 3gp, webm, wmv, m4v, mpeg, ogv, gif, 3gpp, mpg, rm, ts | (p)(f) | None | EnableAudio=True; VideoQuality=30; VideoEncodingSpeed=Medium; VideoScale=1; VideoRotation=270; AudioBitrate=155; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 66 | Rotate right/To Mp4 (low quality) | Mp4 | 1766-1794 | 3gp, avi, bik, flv, m4v, mkv, mov, mp4, mpeg, ogv, webm, wmv, gif, 3gpp, mpg, rm, ts | (p)(f) | None | EnableAudio=True; VideoQuality=20; VideoEncodingSpeed=Medium; VideoScale=1; VideoRotation=270; AudioBitrate=96; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 67 | Rotate right/To Webm | Webm | 1795-1822 | avi, bik, flv, mkv, mov, mp4, 3gp, webm, wmv, m4v, mpeg, ogv, gif, 3gpp, mpg, rm, ts | (p)(f) | None | EnableAudio=True; AudioBitrate=160; VideoQuality=40; VideoScale=1; VideoRotation=270; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 68 | Rotate right/To Ogv | Ogv | 1823-1850 | 3gp, avi, bik, flv, m4v, mkv, mov, mp4, mpeg, ogv, webm, wmv, gif, 3gpp, mpg, rm, ts | (p)(f) | None | EnableAudio=True; VideoQuality=8; VideoScale=1; VideoRotation=270; AudioBitrate=160; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 69 | Rotate right/To Avi | Avi | 1851-1878 | gif, 3gp, avi, bik, flv, m4v, mkv, mov, mp4, mpeg, ogv, webm, wmv, 3gpp, mpg, rm, ts | (p)(f) | None | EnableAudio=True; VideoQuality=27; VideoScale=1; VideoRotation=270; AudioBitrate=190; EnableFFMPEGCustomCommand=False; FFMPEGCustomCommand="" |
| 70 | Rotate right/To Png | Png | 1879-1906 | arw, bmp, cr2, exr, jpg, jpeg, raf, png, psd, svg, tga, tif, tiff, webp, dng, nef, dds, heic, ico, jfif | (p)(f) | None | ImageScale=1; ImageRotation=270; ImageClampSizePowerOf2=False; ImageMaximumSize=0 |
| 71 | Rotate right/To Webp | Webp | 1907-1936 | xcf, arw, bmp, cr2, dds, dng, exr, heic, ico, jfif, jpg, jpeg, nef, png, psd, raf, svg, tga, tif, tiff, webp | (p)(f) | None | ImageQuality=40; ImageScale=1; ImageRotation=270; ImageClampSizePowerOf2=False; ImageMaximumSize=0 |
| 72 | Rotate right/To Jpg | Jpg | 1937-1966 | xcf, arw, bmp, cr2, dds, dng, exr, heic, ico, jfif, jpg, jpeg, nef, png, psd, raf, svg, tga, tif, tiff, webp | (p)(f) | None | ImageQuality=40; ImageScale=1; ImageRotation=270; ImageClampSizePowerOf2=False; ImageMaximumSize=0 |
| 73 | Tempo - Pitch/To Mp3 (25% slower) | Mp3 | 1967-2003 | 3gp, 3gpp, avi, bik, flv, m4v, mkv, mov, mp4, mpg, mpeg, ogv, rm, ts, webm, wmv, aac, aiff, ape, flac, m4a, m4b, mp3, oga, ogg, opus, wav, wma | (p)(f) (slow) | None | AudioEncodingMode=Mp3VBR; AudioBitrate=175; AudioChannelCount=0; EnableFFMPEGCustomCommand=True; FFMPEGCustomCommand=-b:a 192k -filter:a "atempo=0.75" |
| 74 | Tempo - Pitch/To Mp3 (25% faster) | Mp3 | 2004-2040 | 3gp, 3gpp, avi, bik, flv, m4v, mkv, mov, mp4, mpg, mpeg, ogv, rm, ts, webm, wmv, aac, aiff, ape, flac, m4a, m4b, mp3, oga, ogg, opus, wav, wma | (p)(f) (fast) | None | AudioEncodingMode=Mp3VBR; AudioBitrate=175; AudioChannelCount=0; EnableFFMPEGCustomCommand=True; FFMPEGCustomCommand=-b:a 192k -filter:a "atempo=1.25" |
| 75 | Tempo - Pitch/To Mp3 (pitched -1st) | Mp3 | 2041-2077 | 3gp, 3gpp, avi, bik, flv, m4v, mkv, mov, mp4, mpg, mpeg, ogv, rm, ts, webm, wmv, aac, aiff, ape, flac, m4a, m4b, mp3, oga, ogg, opus, wav, wma | (p)(f) (-1st) | None | AudioEncodingMode=Mp3VBR; AudioBitrate=175; AudioChannelCount=0; EnableFFMPEGCustomCommand=True; FFMPEGCustomCommand=-filter:a "rubberband=pitch=0.9438743126816935" |
| 76 | Tempo - Pitch/To Mp3 (pitched +1st) | Mp3 | 2078-2114 | 3gp, 3gpp, avi, bik, flv, m4v, mkv, mov, mp4, mpg, mpeg, ogv, rm, ts, webm, wmv, aac, aiff, ape, flac, m4a, m4b, mp3, oga, ogg, opus, wav, wma | (p)(f) (+1st) | None | AudioEncodingMode=Mp3VBR; AudioBitrate=175; AudioChannelCount=0; EnableFFMPEGCustomCommand=True; FFMPEGCustomCommand=-filter:a "rubberband=pitch=1.059463094352953" |

### 3.3 Catalog-level facts the Go port must keep
* Folder groups present: root (28 presets, rows 1-28), `Scale 75%` (8, rows 29-36), `Scale 25%` (8, rows 37-44), `Scale 720p` (5, rows 45-49), `Scale 1080p` (5, rows 50-54), `Rotate left` (9, rows 55-63), `Rotate right` (9, rows 64-72), `Tempo - Pitch` (4, rows 73-76). 28+8+8+5+5+9+9+4 = 76.
* The XML values override the in-code defaults of § 2.4 in these cases: rows 1/29/37 (Mkv quality 28→30, bitrate 128→155), rows 2/30/38 (Mp4 28→30, 128→155), rows 4/31/39 (Webm bitrate order differs but same values; **no** VideoEncodingSpeed in XML for Webm, matching code), rows 5/32/40 (Ogv 7→8), rows 6/33/41 (Avi 20→27), row 26/63/72 (Jpg quality 90→40). Rows 46/51 deliberately restate code defaults (28/128).
* InputTypes list orders differ between presets (e.g. `To Mkv` puts `3gp` first and `gif` at position 13, while `To Mp4` puts `gif` first); order is preserved verbatim above and must be preserved on re-serialize (order only matters for fidelity, not behavior).
* Row 50 `Scale 1080p/To Mkv` has a distinct ordering: `mpeg, webm, wmv, gif, 3gpp, mpg, ogv, rm, ts` (`ogv` moved to position 15) — transcribed exactly from lines 1308-1324.
* Custom-command values keep their exact spacing, e.g. rows 49/54 contain a double space between `-qscale:a 2` and `-id3v2_version 3` (source lines 1304, 1446).

### 3.4 Preset hierarchy model & collection semantics

* **`/`-delimited FullName**: `FullName.get` = `folders.Join("/") + shortName` where each folder already appends its own `/` (`ConversionPreset.cs:71-85`). `FullName.set` = `Split('/')`; last segment → `ShortName`, remaining segments → `ParentFoldersNames` (`ConversionPreset.cs:87-101`). Deep nesting is unbounded (folder path = the segment list). A trailing `/` in a Name would produce an empty `ShortName`. Duplicate folder names in a branch are allowed in data (UI deduplicates only for new preset names, § 3.5).
* **Exact lookup**: `Settings.GetPresetFromName(string presetName)` (`Settings.cs:27-30`) = `conversionPresets.FirstOrDefault(p => p.FullName == presetName)` — ordinal **case-sensitive** full-path string comparison, first match in file order wins on duplicates, `null` otherwise. The CLI `--conversion-preset <name>` value is matched through it in `Application.xaml.cs:406-416`; on `null`: `Debug.LogError(errorCode: 0x02, "Invalid conversion preset '<name>'.")` + shutdown. The shell extension passes `PresetReference.FullName` verbatim as `--conversion-preset "<FullName>"` (`FileConverterExtension.cs:314-320`), so the same case-sensitive full name round-trips.
* **Duplicate-name behavior**: `Settings.Merge(other)` (`Settings.cs:40-59`): null guard returns `this` unchanged (42-45); for each preset in `other` (iteration order = its file order), **skips** if `FullName` already present in `this` (50-53), else appends (55). Mutates the receiver and returns it. Consequence: on `userSettings.Merge(defaultSettings)` (`Services/SettingsService.cs:103`) user presets of the same full name **shadow** the newer default ones (the defaults are *not* merged per-key — it is whole-preset precedence, user wins). Two presets with identical FullName inside one file are both kept by the serializer; `GetPresetFromName` returns the first; the extension menu de-duplicates by FullName, incrementing `ExtensionRefCount` instead (`FileConverterExtension.cs:223-231`).
* **`Clean()`** — see § 2.4 consequences: per-preset, strips every key not seeded for its `OutputType`; runs over all presets before every save (`Settings.cs:32-38` + `Services/SettingsService.cs:193`).
* **Merge of defaults with user overrides** (two mechanisms, do not confuse):
  1. Post-install refresh (`Services/SettingsService.cs:89-99`): delete from user settings every preset with `IsDefaultSettings == true` (iterate backwards, `RemoveAt`), then append every default-catalog preset whose `FullName` is not present (i.e., user-customized *copies* that kept `IsDefaultSettings=true` are replaced by fresh defaults; user presets that were renamed/flagged false survive and shadow new defaults of the same name). The whole result (user file + defaults) is then saved — so **`Settings.user.xml` contains the full effective catalog**, defaults included, each still tagged `IsDefaultSettings="true"`.
  2. Runtime dictionary merge (`ConversionPreset.Settings` setter, `ConversionPreset.cs:247-273`): add-or-overwrite per key, used by the engine's settings-override plumbing, not by file loading (loading goes key-by-key through `SetSettingsValue`).

### 3.5 UI-generated preset identity rules (affect data files)

* New preset default name = resource `DefaultPresetName` = **"New preset"** (`Properties/Resources.resx:433-435`); uniqueness loop `SettingsViewModel.cs:559-566`: candidate `"New preset"`, then `"New preset (2)"`, `"New preset (3)"`, and onward with an incrementing `index` while a duplicate exists — checked against sibling **ShortName** only (not FullName) in the current folder node.
* Duplicate preset copy constructor (`ConversionPreset.cs:42-66`) copies folders, OutputType, InputTypes(+extras), template, and all settings; its `outputFileNameTemplate` initial value for freshly created presets is `"(p)(f)"` (`ConversionPreset.cs:39`).
* On Save/Export, `ParentFoldersNames` are recomputed from the tree before serialization (`SettingsViewModel.cs:443-458, 477-478, 673-674`).

---

## 4. MIGRATIONS v1 → v2 → v3 → v4

Current schema version: `Settings.Version = 4` (`Settings.cs:16`), written into `SerializationVersion` on save (default via property initializer `Settings.cs:61-66`).

### 4.1 Trigger conditions (both call sites)

| Site | Condition | Actions | Refs |
|---|---|---|---|
| Normal load | `userSettings != null && userSettings.SerializationVersion != Settings.Version` | `MigrateSettingsToCurrentVersion(userSettings)`; log `"File converter settings has been imported from version {old} to version {new}."`; set `SerializationVersion = 4`; **`Save(userSettings)` immediately** (persists migration even if user never hits Save) | `Services/SettingsService.cs:153-160` |
| Post-install (`--post-install-init`) | same condition, evaluated on the user file | same migration + log `Debug.Log($"File converter settings have been imported from version {userSettings.SerializationVersion} to version {Settings.Version}.")` (note: the post-install variant says "have been imported", the startup-load variant at line 157 says "has been imported") + set version to 4; **no immediate save** — the merged result is saved at line 104 | `Services/SettingsService.cs:79-87, 103-104` |
| `SerializationVersion` absent in XML | XmlSerializer default `int` = 0 → `0 != 4` → migration runs with `settingsVersion = 0`, so **all `<= N` rules apply** | | `Settings.cs:61-66`, `SettingsService.Migration.cs:12` |

`MigrateSettingsToCurrentVersion` (`Services/SettingsService.Migration.cs:10-22`): reads `int settingsVersion = settings.SerializationVersion` (line 12); if `ConversionPresets != null`, applies `MigrateConversionPresetToCurrentVersion(preset, settingsVersion)` to **every preset** (15-21). No app-level (non-preset) migration logic exists in v2.2.0. No try/catch: any throw aborts `Load`/`PostInstallationInitialization` (in `Load` the call is *outside* the deserialization try block, so a migration exception escapes `SettingsService` construction (triggered lazily via `Ioc.Default.GetRequiredService<ISettingsService>()`) → app crash; in post-install it escapes `Application.OnStartup` uncaught (no local try/catch around the call at `Application.xaml.cs:264-272`) → non-zero exit → installer error).

### 4.2 Rule inventory (every rule that exists in the source)

| ID | Gate | Scope | Rule | Refs |
|---|---|---|---|---|
| R1 | `settingsVersion <= 2` | key `VideoEncodingSpeed` | if the raw string is not a parseable `VideoEncodingSpeed` enum member, rewrite spaced legacy values: `"Ultra Fast"` → `"UltraFast"`, `"Super Fast"` → `"SuperFast"`, `"Very Fast"` → `"VeryFast"`, `"Very Slow"` → `"VerySlow"`. Values that already parse (e.g. `Medium`, `Faster`, `Fast`, `Slow`, `Slower`, and ironically also any pre-existing `VeryFast`) are left untouched; unparseable values not in the four legacy spellings (e.g. `"Turbo"`) are silently left as-is. | `Services/SettingsService.Migration.cs:26-55` (enum `ConversionJobs/VideoEncodingSpeed.cs:5-16`) |
| R2 | `settingsVersion <= 3` | key `ImageScale` | decimal-comma repair (GitHub issue #5): `scale.Replace(',', '.')` — e.g. `"0,75"` → `"0.75"`. Only if the key is present on the preset. | `Services/SettingsService.Migration.cs:57-64` |
| R3 | `settingsVersion <= 3` | key `VideoScale` | same comma→dot repair for `VideoScale`. | `Services/SettingsService.Migration.cs:66-70` |
| R4 | **no gate** (fires on every deserialization, any version) | key rename `Bitrate` → `AudioBitrate` | in `ConversionPreset.XmlSerializableSettings` setter: when a `<Settings Key="Bitrate" Value="v" />` child is read, the value is stored under `AudioBitrate` instead (and the original key is not stored). | `ConversionPreset/ConversionPreset.cs:201-206` (`ConversionSettingKeys.AudioBitrate`) |
| R5 | **no gate** (fires on every deserialization, any version) | key rename `Encoding` → `AudioEncodingMode` | in the same `ConversionPreset.XmlSerializableSettings` setter loop: when a `<Settings Key="Encoding" Value="v" />` child is read, the value string is stored **verbatim** under `AudioEncodingMode` and the original `Encoding` key is never stored. What happens next is decided by relevance + parsing, not by the migrator: if the preset's `OutputType` does not seed `AudioEncodingMode` (everything except Mp3 and Wav — § 2.4), `SetSettingsValue` silently drops it (`ConversionPreset.cs:339-342`); if it does seed it, the untouched value string is later fed to `GetSettingsValue<EncodingMode>()` → `Enum.Parse` (case-**sensitive**, `ConversionPreset.cs:379-382`), so any legacy spelling outside `Wav8|Wav16|Wav24|Wav32|Mp3VBR|Mp3CBR` throws inside `FillFFMPEGArgumentsList`, which `PrepareConversion` converts to `ErrorDuringJobInitialization` (`docs/01` § 5.2 step 8). The v2.2.0 source contains **no** value translation for `Encoding` — only the key rename. | `ConversionPreset/ConversionPreset.cs:208-212` (`ConversionSettingKeys.AudioEncodingMode`) |
| R6 | implicit, always | relevance pruning | during R4/R5/every key load, `SetSettingsValue` drops keys irrelevant to the preset's `OutputType` (§ 2.4 table) — effectively removes obsolete keys (e.g. a v1 `Bitrate` inside a Wav preset resolves to `AudioBitrate` then gets discarded because Wav seeds no `AudioBitrate`). | `ConversionPreset/ConversionPreset.cs:339-342` |
| R7 | implicit, always | `InputTypes` normalization | lowercase (`OnDeserializationComplete` → line 295-298) + `CoerceInputTypes` removal of category-incompatible extensions (293-301, 392-409; matrix `Helpers.cs:192-232`). | `ConversionPreset/ConversionPreset.cs:293-301` |
| R8 | implicit, always | app-level clamp | `DurationBetweenEndOfConversionsAndApplicationExit` clamped into [0,10]. | `Settings.cs:242` |
| R9 | on `--post-install-init` | structural refresh | presets with `IsDefaultSettings=true` are removed from user data and re-appended from the current default catalog via `Merge` (user wins on name collision); then `SerializationVersion` is force-set to 4 (line 86) before save. This is how renamed/removed *default presets* (not keys) heal across upgrades. | `Services/SettingsService.cs:89-99, 103-104` |
| R10 | after migration | version stamp | `userSettings.SerializationVersion = Settings.Version` (=4). Normal-load path persists right away (line 159); post-install path stamps then saves merged file (lines 86, 104). | `Services/SettingsService.cs:86, 153-159` |

**Counting**: 10 migration rules total (3 version-gated transform rules R1–R3, 2 always-on key renames R4–R5, 3 always-on normalization rules R6–R8, plus the 2 post-install/version-stamp steps R9–R10). Renamed keys found exhaustively: exactly `Bitrate→AudioBitrate` and `Encoding→AudioEncodingMode`. **Removed/retired keys** (present in the key-name universe but never seeded ⇒ deleted by R6/Clean): `EnableVideo` (declared `ConversionPreset.cs:621`, seeded nowhere), plus every cross-type key mismatch noted in § 2.4. No v1→v2 *structural* rule (element renames, root changes) exists anywhere in the source — the `<= 2` and `<= 3` gates are the only version-sensitive code; v2→v3 and v3→v4 required no data changes in 2.2.0's migrator (history in `CHANGELOG.md`: "Fixes: Issue where settings serialization version was not updated." line 198; "Tech: Annotate the conversion presets to know if there are default preset or user preset in order to improve the upgrade process." line 182; "Fixes: Issue where tempo/pitch conversion settings were not considered as default settings resulting is some issues during backward compatibility check." line 43).

Error handling summary: migration functions themselves throw only via `SetSettingsValue` null-guards (`ConversionPreset.cs:329-337`); R1's failed `Enum.TryParse` does **not** throw. Surrounding handlers are those of § 1.4 (corrupt-file auto-delete happens before migration; migration exceptions are unhandled). Go port recommendation: apply renames (R4/R5) at decode time, then R1–R3 gated by read version, then R6–R8 normalization, exactly mirroring this order.

---

## 5. FILENAME TEMPLATE ENGINE (`Application/FileConverter/PathHelpers.cs`, 219 lines)

Entry point: `PathHelpers.GenerateFilePathFromTemplate(string inputFilePath, OutputType outputFileExtension, string outputFilePathTemplate, int numberIndex, int numberMax)` (`PathHelpers.cs:142`), reached via `ConversionPreset.GenerateOutputFilePath(inputFilePath, numberIndex, numberMax)` (`ConversionPreset/ConversionPreset.cs:322-325`), which `ConversionJob` calls per output file with `numberIndex = fileIndex+1`, `numberMax = outputFilesCount` (`ConversionJobs/ConversionJob.cs:247`).

### 5.1 Exact order of operations (every statement, with line refs)

1. **Guard** (144-147): `inputFilePath` null/empty → return the literal error string `"Invalid input file path (argument 0)."` (yes — an error *string* is returned in-band; callers `IsPathValid` it later and it fails at `ConversionJob.cs:249`).
2. **Input extension** (149): `inputExtension = Path.GetExtension(inputFilePath).Substring(1)` — dot removed. Edge: file *without* extension → `GetExtension` returns `""` → `Substring(1)` throws `ArgumentOutOfRangeException` (uncaught here; surfaces in job init). Files like `.bashrc` → extension = whole name.
3. **Stem path** (150): `inputPathWithoutExtension = inputFilePath[0 .. len - inputExtension.Length - 1]` (drops the `.ext`).
4. **Output extension** (151): `outputExtension = outputFileExtension.ToString().ToLowerInvariant()` — always the `OutputType` name (`"mp4"`, `"jpg"`; enum `OutputType.cs:5-26`), never taken from the template.
5. **Empty-template fast path** (153-157): template null/empty → return `inputPathWithoutExtension + "." + outputExtension` (input folder & name preserved).
6. **Base parts** (159-164): `fileName = Path.GetFileName(inputPathWithoutExtension)` (stem only, no extension); `parentDirectory = Path.GetDirectoryName(inputPathWithoutExtension)`; if it doesn't end with `\` (platform `DirectorySeparatorChar`), append `\`. So `(p)`/`(path)` always end with a trailing separator.
7. **Directory split** (166): `directories = parentDirectory[0 .. len-1].Split('\')` — drop the trailing separator, split on `\`. For `C:\Music\Artist\Album\Song.wav`: `["C:", "Music", "Artist", "Album"]` (length 4; the **drive token `C:` is element 0**, and for UNC prefixes like `\\srv\share\dir\file.wav` the split yields leading **empty strings** — see § 5.3 edge cases).
8. **Literal replacements** in this exact sequence (169-200), each an ordinal, case-sensitive `string.Replace` (all occurrences), applied to the progressively rewritten string:

| Step | Lines | Token(s) → value | Notes |
|---|---|---|---|
| a | 171-172 | `(path)` → parentDirectory; then `(p)` → parentDirectory | Long alias first; both produce identical text (trailing `\` included). |
| b | 174-176 | `(filename)` → fileName; `(f)` → fileName; **`(F)`** → `fileName.ToUpperInvariant()` | Uppercase variant is a distinct token (case-sensitive Replace). |
| c | 178-180 | `(outputext)` → outputExtension; `(o)` → outputExtension; **`(O)`** → uppercase outputExtension | Uppercase ext like `MP4` obtainable this way even though the appended final extension (step k) is always lowercase. |
| d | 182-184 | `(inputext)` → inputExtension; `(i)` → inputExtension; **`(I)`** → uppercase inputExtension | inputExtension has no dot (step 2). |
| e | 186-188 | `(p:d)` then `(p:documents)` → `Environment.SpecialFolder.MyDocuments` + `"\"` | Always trailing backslash appended by `+ "\\"`. |
| f | 190-192 | `(p:m)` then `(p:music)` → MyMusic + `\` | |
| g | 194-196 | `(p:v)` then `(p:videos)` → MyVideos + `\` | |
| h | 198-200 | `(p:p)` then `(p:pictures)` → MyPictures + `\` | Windows known-folder redirection applies (OneDrive-moved folders resolved). |

   Token collision note: `(p:d)`, `(p:m)`, `(p:v)`, `(p:p)` and their long aliases `(p:documents)`, `(p:music)`, `(p:videos)`, `(p:pictures)` are **not** affected by step a because `"(p)"` requires the closing paren; order within each alias pair is irrelevant but kept.
9. **Ancestor directory tokens** (202-206): for `index = 0 .. directories.Length-1`:
   ```csharp
   outputPath = outputPath.Replace($"(d{directories.Length - index - 1})", directories[index]);
   outputPath = outputPath.Replace($"(D{directories.Length - index - 1})", directories[index].ToUpperInvariant());
   ```
   **Index math: token number N = `directories.Length - index - 1`**, i.e. `(d0)` = `directories[^1]` = the *immediate parent folder of the (extension-stripped) input file*, `(d1)` = grandparent, continuing until `(d{depth-1})` = element 0 = the **drive token including the colon, e.g. `C:`** (no trailing slash!). `(DN)` = same mapping uppercased. Replacement order: high numbers first (index 0 rewrites `(d3)` before `(d2)` before `(d1)` before `(d0)`), which matters only if a folder name itself contains token-like text. Out-of-range tokens `(dN)` with N ≥ depth or N < 0 are **left in the output verbatim** (parentheses survive `IsPathValid` since `(` `)` are legal filename chars → literal folder/file names like `(d9)` can be produced).
10. **Counter tokens** (208-209): `(n:i)` → `numberIndex.ToString()` (current output file, **1-based**), `(n:c)` → `numberMax.ToString()` (total outputs; 1 for non-paged conversions — `ConversionJob.cs:235-247`). No zero-padding.
11. **Date tokens** (211, regex at line 19): `dateRegex = new Regex(@"\(d:(?<format>[^)]*)\)")`; `Regex.Replace(outputPath, m => DateTime.Now.ToString(m.Groups["format"].Value).Replace('/', '-').Replace(':', '\''))`. Any .NET custom/standard format string works (`yyyy`, `MM`, `dd`, `HH`, `mm`, `ss`, combinations). Sanitization is applied to the *rendered* date only: `/` → `-` and `:` → `'` (apostrophe), making Windows-illegal characters safe. `(d:)` with empty format → `ToString("")` = invariant full date. The regex `[^)]*` means a format cannot contain `)`. Note `(dN)` step (9) runs **before** this and cannot collide (tokens there lack the `:`).
12. **Extension append** (213): `outputPath += "." + outputExtension` — unconditional; even a template that already ends with `(o)` gets `.ext` appended (e.g. `(p)(f).(o)` → `name.mp4.mp4`).
13. Return (215). **Unknown tokens are never stripped** — anything not matching steps 8-11 survives verbatim into the path.

### 5.2 `GenerateUniquePath(string path, params string[] blacklist)` (`PathHelpers.cs:98-111`)

```csharp
string baseExtension = Path.GetExtension(path);
string basePath = path.Substring(0, path.Length - baseExtension.Length);
int index = 2;
while (File.Exists(path) || (blacklist != null && Array.Exists(blacklist, match => match == path)))
{
    path = $"{basePath} ({index}){baseExtension}";
    index++;
}
return path;
```
* Extension is split off with `Path.GetExtension`; result: `dir\name (2).ext`, then `dir\name (3).ext`, and onward with the counter starting at 2; ordinal exact string comparison for blacklist membership (`match == path`, case-**sensitive** C# `==`); `File.Exists` only (a *directory* with the same name does **not** block the path and never increments).
* No-extension paths (folders, e.g. `%LOCALAPPDATA%\FileConverter\Diagnostics-1h2m3s`) → `baseExtension=""` → the suffix is appended to the whole folder path, producing `%LOCALAPPDATA%\FileConverter\Diagnostics-1h2m3s (2)`.
* Blacklist is the set of already-assigned output paths in the same batch (`ConversionJob.cs:279` passes `this.OutputFilePaths`, containing nulls/empties for not-yet-generated slots — those never match). The original path itself is checked first (loop condition), so the function also handles "path free → return as-is".
* Callers: batch uniqueness (`ConversionJob.cs:279`), input-rename escape `_TEMP` (`ConversionJob.cs:262-265`, builds `<stem>_TEMP<ext>` and uniquifies before `File.Move`), archive move (`ConversionJob.cs:437`), intermediate temp files in `ConversionJob_Gif.cs:47`, `ConversionJob_Ico.cs:38`, `ConversionJob_Excel.cs:82`, `ConversionJob_Word.cs:74`, `ConversionJob_PowerPoint.cs:73`, `ConversionJob_ExtractCDA.cs:109` (each `GenerateUniquePath(tempPath + fileName + ".<ext>")`), diagnostics dir (`Diagnostics/Debug.cs:43`), diagnostics log file (`Diagnostics/DiagnosticsData.cs:63`).

### 5.3 `IsPathValid` (`PathHelpers.cs:60-63`, regex at line 16)

```
^(?:\\\\[^\\/:*?"<>|\r\n]+\\|[a-zA-Z]:\\)(?:[^\\/:*?"<>|\r\n]+\\)*[^\.\\/:*?"<>|\r\n][^\\/:*?"<>|\r\n]*$
```
Decoded, whole-string anchored:
* **Prefix**: either UNC `\\<server>\` where `<server>` is ≥1 char not in `\ / : * ? " < > | CR LF` followed by `\`, **or** a drive letter `[a-zA-Z]:\`. (No forward-slash paths, no relative paths.)
* **Zero or more** directory segments, each = ≥1 char of the illegal-char-excluded set followed by `\`. Consecutive separators therefore fail (`\ \` empty segment not allowed).
* **Final segment** (file name): first char must **not** be `.` and not any illegal char (`\ / : * ? " < > | CR LF`); remaining chars any except illegal. So: filenames starting with `.` are rejected; empty filename rejected; names with spaces/parens/`+`/non-ASCII accepted.
* **Not implemented despite folklore**: no reserved-device-name check (CON, PRN, AUX, NUL, COM1-COM9, LPT1-LPT9 all pass the regex), no 260-char MAX_PATH check, no trailing-dot/space check, no check of intermediate segment names against the "no trailing dot" rule. Go port replicates the regex literally; `PresetNode.Validate` layers extra checks on top for the settings UI (§ 5.6).

Related: `IsPathDriveLetterValid` (21-24) uses `driveLetterRegex = [a-zA-Z]:\\` **un-anchored** — true if a drive prefix appears *anywhere*; `GetPathDriveLetter` (26-29) returns the first match value (`Groups[0].Value`, e.g. `C:\`) or `""` when none.

### 5.4 Other PathHelpers utilities

* `GetFileName(path)` (65-70): regex `[^\\]*` with `RegexOptions.RightToLeft` (line 17) — matches are enumerated right-to-left, so `matchCollection[0]` is the **trailing run of non-backslash characters**; returns `null` only if the regex produced no match (practically it can return `""`, e.g. path ending with `\`). Does **not** treat `/` as separator. (Used by `PresetNode.Validate`, line 184.)
* `GetDrive(path)` (72-79): from `directoryRegex` (line 18): `^(?<drive>\\\\[^\\/:*?"<>|\r\n]+\\|[A-Za-z]:\\)(?:(?<folders>[^\\]*)\\)*` — returns the named `drive` capture (UNC `\\srv\share\` — includes the first two components — or `C:\`) or `null` when the string has no valid prefix.
* `GetDirectories(path)` (81-96): yields every `folders` capture (the segments **between** drive and filename, each captured *without* its trailing `\`); note `[^\\]*` is **star**, so empty segments (double backslashes, or the tail after the drive) **are yielded as empty strings**; no match / no group → empty sequence.
* `CreateFolders(filePath)` (113-140): rebuilds the path drive-first, walks `GetDirectories` segments appending each + `\`, and `Directory.CreateDirectory` any missing prefix (125-130); on any exception → `Debug.Log($"Can't create directories for path {filePath}")` + return false (131-135); returns true otherwise (also true when nothing to create). Called from `ConversionJob.cs:270-274` before conversion (failure → `Properties.Resources.ErrorFailToCreateOutputPathFolders`).
* `IsOnCDDrive(path)` (31-51): first drive-letter match's `pathDriveLetter[0]` compared (ordinal, case-sensitive) against `Ripper.CDDrive.GetCDDriveLetters()`; no drive prefix → false. Sets `ConversionFlags.CdDriveExtraction` in `ConversionJob.cs:294-297`.
* `GetCDATrackNumber(path)` (53-58): regex `[a-zA-Z]:\\Track([0-9]+)\.cda` (line 15), `int.Parse` of group 1 — assumes a match (`Groups[1]` empty → `FormatException`); used by CDA extraction jobs (doc 01).
* Regex statics (14-19) are the only fields; class is `static`, all members `public static`.

### 5.5 Template token catalog (complete)

| Token | Kind | Value | Case variant | Ref (PathHelpers.cs) |
|---|---|---|---|---|
| `(path)` | literal | input parent dir + trailing `\` | — | 171 |
| `(p)` | literal | same as `(path)` | — | 172 |
| `(filename)` | literal | input file stem (no ext) | `(F)` uppercase → 176 | 174 |
| `(f)` | literal | same as `(filename)` | `(F)` | 175 |
| `(F)` | literal | stem uppercased (invariant) | — | 176 |
| `(outputext)` | literal | lowercase OutputType name | `(O)` uppercase → 180 | 178 |
| `(o)` | literal | same as `(outputext)` | `(O)` | 179 |
| `(O)` | literal | output ext uppercased | — | 180 |
| `(inputext)` | literal | input ext, no dot | `(I)` uppercase → 184 | 182 |
| `(i)` | literal | same as `(inputext)` | `(I)` | 183 |
| `(I)` | literal | input ext uppercased | — | 184 |
| `(p:d)` / `(p:documents)` | literal | MyDocuments + `\` | — | 187-188 |
| `(p:m)` / `(p:music)` | literal | MyMusic + `\` | — | 191-192 |
| `(p:v)` / `(p:videos)` | literal | MyVideos + `\` | — | 195-196 |
| `(p:p)` / `(p:pictures)` | literal | MyPictures + `\` | — | 199-200 |
| `(dN)`, N=0..depth-1 | dynamic | N-th ancestor folder (0 = immediate parent; depth-1 = drive token `X:`) | `(DN)` uppercase | 202-206 |
| `(n:i)` | literal | numberIndex (1-based page/output number) | — | 208 |
| `(n:c)` | literal | numberMax (total outputs) | — | 209 |
| `(d:<fmt>)` | regex family | `DateTime.Now.ToString(fmt)` sanitized `/`→`-`, `:`→`'` | — | 211 (regex 19) |

Totals: **21 fixed literal token spellings** (`(path)`, `(p)`, `(filename)`, `(f)`, `(F)`, `(outputext)`, `(o)`, `(O)`, `(inputext)`, `(i)`, `(I)`, `(p:d)`, `(p:documents)`, `(p:m)`, `(p:music)`, `(p:v)`, `(p:videos)`, `(p:p)`, `(p:pictures)`, `(n:i)`, `(n:c)`) **+ 3 counted token forms** — `(dN)`, its uppercase sibling `(DN)`, and the regex family `(d:<fmt>)` — giving **21 + 3 = 24 distinct token forms** recognized by the engine (`(dN)`/`(DN)` are unbounded in N, so the *spellings* are generated, not enumerated). All matching is ordinal & **case-sensitive** (uppercase single letters are distinct tokens, not case-insensitive forms). Unknown tokens pass through untouched; the final `.ext` is appended no matter what (5.1 step 12).

### 5.6 Template validation feedback (settings UI, uses the same engine)

`PresetNode.Validate("OutputFileNameTemplate")` (`ViewModels/PresetNode.cs:155-233`): renders `GenerateOutputFilePath(Properties.Resources.OutputFileNameTemplateSample, numberIndex: 1, numberMax: 3)` (line 168; sample path = `C:\Music\Artist\Album\Song.wav`, `Properties/Resources.resx:258-260`). Errors, in order: empty result → "The output filename template must produce a non empty result." (169-172); `!IsPathValid` → if `!IsPathDriveLetterValid` "The output filename template must define a root (for example c:\, use (p) to use the input file path)." (178-181); `GetFileName == null` "The output file name must not be empty (use (f) to use the name of the input file)." (184-188); filename contains `Path.GetInvalidFileNameChars()` → per-char message (190-197); middle path (chars `3..len-3-|filename|`) contains `Path.GetInvalidPathChars()` → per-char message (199-213); split-on-`\` empty directory segment → the source string is `"The output directory name must not be empty (use (d0), (d1), " + three-ASCII-dot-ellipsis + " to use the name of the parent directories of the input file)."` rendered at `PresetNode.cs:206` and `PresetNode.cs:221` (215-223); fallback "The output filename template is invalid" (225). Conversion-time validation is only `IsPathValid` (`ConversionJob.cs:249-254` → `Properties.Resources.ErrorInvalidOutputPath`).

### 5.7 DUPLICATION GOTCHA — `PathHelpers.cs` × 2 projects, `XmlHelpers.cs` × 2 projects

The task brief assumed near-duplicate files; the verified reality is more subtle and must be unified deliberately:

* `Application/FileConverter/PathHelpers.cs` — **6 regexes**, not 5: `driveLetterRegex`(14), `cdaTrackNumberRegex`(15), `pathRegex`(16), `filenameRegex`(17, `RegexOptions.RightToLeft`), `directoryRegex`(18), `dateRegex`(19); members: `IsPathDriveLetterValid`, `GetPathDriveLetter`, `IsOnCDDrive`, `GetCDATrackNumber`, `IsPathValid`, `GetFileName`, `GetDrive`, `GetDirectories`, `GenerateUniquePath`, `CreateFolders`, `GenerateFilePathFromTemplate`. Pure string/path logic + filesystem queries. **Contains no knowledge of where settings live.**
* **`Application/FileConverterExtension/PathHelpers.cs` (namespace `FileConverterExtension`, 77 lines)** — completely different class of the *same name*: static config-location resolver only — `UserSettingsFilePath` (14), `DefaultSettingsFilePath` (16-28), `FileConverterRegistryKey` (30-45, throws on missing HKCU key), `FileConverterPath` (47-58), `GetUserDataFolderPath` (60-74, side-effect: **creates** `%LOCALAPPDATA%\FileConverter`). It references *no* template engine; there is **no duplicate implementation** of tokens.
* The coupling: the app's `PathHelpers` never defines the storage paths; every consumer in the app calls `FileConverterExtension.PathHelpers.UserSettingsFilePath/DefaultSettingsFilePath/GetUserDataFolderPath` instead (e.g. `Services/SettingsService.cs:35, 48, 68, 121, 199`, `Registry.cs:87`). So the *main app depends on the shell-extension assembly for its own configuration topology* — an artifact of history that the Go port should place in one package (`internal/config` + `internal/pathtpl`), not mirrored per-binary.
* **`XmlHelpers.cs` duplication**: the extension file holds 100% of the logic; the app file is a 29-line wrapper adding (a) the `OnDeserializationComplete` post-hook (app `XmlHelpers.cs:11-14` + `IXmlSerializable.cs:5-8`) and (b) an exception-swallowing `LogError` around saves (app `XmlHelpers.cs:23-26`). Behavioral asymmetry to preserve consciously: **loads** from the wrapper propagate exceptions to callers (each caller decides), **saves** never propagate (silent data-loss risk if the file can't be written — the temp-file comment at `Services/SettingsService.cs:195` reveals the intended-but-removed registry step).
* Name-space trap: `FileConverter.PathHelpers` vs `FileConverterExtension.PathHelpers`, and `FileConverter.XmlHelpers` vs `FileConverterExtension.XmlHelpers`, plus `FileConverter.Version` (struct, `Version.cs`) vs `System.Version`, and `FileConverter.Diagnostics.Debug` vs `System.Diagnostics.Debug` (alias `using Debug = FileConverter.Diagnostics.Debug;` at `Services/SettingsService.cs:14`, while `Application.xaml.cs:20` imports System.Diagnostics too). In Go: single `pathtpl`, `xmlstore`, and `configpaths` packages; no per-binary duplicates.

### 5.8 Command-line surface touching these files (for completeness)

`FileConverter.exe` argument handling (`Application.xaml.cs:218-384`): `--post-install-init` (264-272, err 0x0F), `--register-shell-extension <dll>` (274-292, err 0x0B/0x0C), `--unregister-shell-extension <dll>` (294-312, err 0x0D/0x0E), `--version` (314-317, prints to stdout), `--settings` (319-321), `--conversion-preset "<FullName>"` (323-333, err 0x01 missing value / 0x02 unknown preset), `--input-files <txt>` (335-363, err 0x02/0x03; one path per line), `--verbose` (365-370), unknown `--x` → log "Unknown application argument: '--x'." (372-374); non-option args are input file paths (377-380); zero args → help page (239-244). The extension emits exactly `--conversion-preset "<name>" "<file1>" "<file2>"` (space-separated quoted paths, `FileConverterExtension.cs:322-331`) or, past 8000 chars, `--conversion-preset "<name>" --input-files "%TEMP%\file-converter-input-list[-N].txt"` (`FileConverterExtension.cs:24, 300-363`) and `--settings` (`FileConverterExtension.cs:285-297`).

---

## Appendix A — verification notes & ambiguities

* `Settings.default.xml` read in full (all 2,117 lines). Independent recount in Phase 1.5, not by
  text grep but by XML parse (`xml.etree`): root tag `Settings`, root attribute
  `SerializationVersion="4"`, **76** `<ConversionPreset>` child elements (76 opening tags, 76 closing
  tags, 76 distinct `Name` values, all `IsDefaultSettings="true"`), 3 app-level children
  (`MaximumNumberOfSimultaneousConversions=2` line 3, `CheckUpgradeAtStartup=true` line 2115,
  `CopyFilesInClipboardAfterConversion=false` line 2116). OutputType histogram of the 76 presets:
  Mp4 11, Mkv 8, Webm 7, Ogv 7, Avi 7, Mp3 7, Png 6, Webp 5, Jpg 5, Ogg 3, Flac 3, Gif 2,
  Wav 1, Aac 1, Avif 1, Ico 1, Pdf 1 = 76. § 3's 76 rows were machine-diffed against the parsed XML
  (name, OutputType, XML line range, every `InputTypes` element **in file order**, template, post
  action, every `Key=Value` **in file order**): **0 mismatches**.
* Ambiguity 1: `IsExternalPreset` — the task brief mentioned it; **it does not exist anywhere in the v2.2.0 source** (zero grep hits). Only `IsDefaultSettings` (§ 2.3).
* Ambiguity 2: `DisplayPresetIcons` — no writer exists in the repository (neither C# nor `Product.wxs`); it is read with default `false` (`FileConverterExtension.cs:49-61`). Historical installers presumably created it; v2.2.0 treats it as optional user-set registry value.
* Ambiguity 3: no code path performs a *structural* v1→v2 or v3→v4 transform; the migrator only has the `<=2` and `<=3` gates (§ 4.2). Version numbers 1→2→3→4 differences beyond the gated rules cannot be recovered from this source alone.
* Ambiguity 4: the exact `<?xml version="1.0" encoding="utf-8"?>` declaration emitted by machine-saves depends on `XmlWriter` defaults over a `StreamWriter` (utf-8); no runtime-generated `Settings.user.xml` sample ships in the repo, so byte-level output was inferred from `XmlHelpers.cs:60-66`, not observed.
* Ambiguity 5: `Registry.xml` save timing is finalizer-only (`Registry.cs:16-20, 135-148`); a killed process may lose registry-store updates (e.g. the next update check just re-runs).
* Nothing was written, modified, or built inside `FileConverter/`; the only file created is `file-converter-go/docs/02_PRESETS_AND_FILES.md`.
