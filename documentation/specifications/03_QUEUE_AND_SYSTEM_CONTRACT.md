# 03 — QUEUE & SYSTEM CONTRACT (Shell Extension · CLI · Queue Lifecycle · Windows/UI · Diagnostics · Upgrade · Localization)

**Phase-1 reverse-engineering specification — AGENT 3 deliverable.**
Source of truth: legacy C# `FileConverter/` (File Converter v2.2.0). All `file:line` references are relative to the legacy `FileConverter/` directory. This document is READ-EXTRACTED, never invented. Section 6 is explicitly marked **GO BLUEPRINT** (derived requirements, not legacy behavior).

Companion documents (cross-referenced, NOT re-documented here):
- `documentation/specifications/01_COMPRESSION_ENGINE.md` — FFmpeg/ImageMagick/Office/GIF/ICO conversion math, progress parsing, bitrate formulas.
- `documentation/specifications/02_PRESETS_AND_FILES.md` — XML settings/templates data model (`Settings.default.xml`, preset schema, migration history).

Verified totals (re-checked at the end of this document):
- **8** named CLI flags + positional paths + zero-arg help mode.
- **10** distinct error codes (0x01, 0x02, 0x03, 0x04, 0x05, 0x0B, 0x0C, 0x0D, 0x0E, 0x0F) emitted at **12** coded `Debug.LogError` call sites — 10 in `Application.xaml.cs` (0x02 appears twice) + 2 in `Helpers.cs` (0x05 appears twice).
- **5** windows (Help, Main, Settings, Diagnostics, Upgrade).
- **29** `.resx` files under `Application/FileConverter/Properties/` (1 neutral `Resources.resx` + 28 culture-named files, including the mis-named `FileConverter.ur.resx`).
- **161** string keys in `Application/FileConverter/Properties/Resources.resx` (full table in §5.2).

---

## 1. WINDOWS SHELL EXTENSION (COM) CONTRACT

### 1.1 Assembly, registration and identity

| Item | Value | Source |
|---|---|---|
| Extension class | `FileConverterExtension.FileConverterExtension : SharpContextMenu` | `Application/FileConverterExtension/FileConverterExtension.cs:22` |
| COM visibility + class GUID | `[ComVisible(true), Guid("AF9B72B5-F4E4-44B0-A3D9-B55B748EFE90")]` | `Application/FileConverterExtension/FileConverterExtension.cs:20` |
| Shell association | `[COMServerAssociation(AssociationType.AllFiles)]` (SharpShell attribute → registers on all file types) | `Application/FileConverterExtension/FileConverterExtension.cs:21` |
| SharpShell version | `SharpShell 2.7.2` (PackageReference) | `Application/FileConverterExtension/FileConverterExtension.csproj:92-94` |
| Assembly-level COM default | `[assembly: ComVisible(false)]`, typelib GUID `86f3928d-94ef-4d27-8235-1074894e9b5f` | `Application/FileConverterExtension/Properties/AssemblyInfo.cs:19-22` |
| Extension assembly version | `AssemblyVersion 1.2.1.0`, `AssemblyFileVersion 1.2.1.0` | `Application/FileConverterExtension/Properties/AssemblyInfo.cs:34-35` |
| Strong name | `<SignAssembly>true</SignAssembly>`, `<AssemblyOriginatorKeyFile>FileConverterExtensionKey.snk</AssemblyOriginatorKeyFile>` (file `FileConverterExtension/FileConverterExtensionKey.snk` present) | `Application/FileConverterExtension/FileConverterExtension.csproj:33-38` |
| Target framework / platform | `.NET Framework v4.8`; x64 and AnyCPU configurations | `Application/FileConverterExtension/FileConverterExtension.csproj:12, 39-48` |
| App manifest | `asInvoker` requested execution level; `dpiAware=true`; no supportedOS list (commented out) | `Application/FileConverterExtension/app.manifest:19, 53-57` |
| Embedded icons | `ApplicationIcon`, `FolderIcon`, `PresetIcon`, `SettingsIcon` (4 `System.Drawing.Icon` file refs) | `Application/FileConverterExtension/Properties/Resources.resx:121-132`, `Properties/Resources.Designer.cs:66-96` |

### 1.2 Registration / unregistration (admin path)

Registration is performed by the **main app** (invoked by MSI custom actions), not by the DLL itself:

- `Helpers.RegisterShellExtension(string shellExtensionPath)` — `Application/FileConverter/Helpers.cs:110-140`:
  1. `Application.IsInAdmininstratorPrivileges` must be true (`WindowsPrincipal(WindowsIdentity.GetCurrent()).IsInRole(WindowsBuiltInRole.Administrator)` — note legacy spelling "Admininstrator", `Application.xaml.cs:61-67`). If false: `Debug.LogError("File Converter needs administrator privileges to register the shell extension.")` (no error code) and return false (`Helpers.cs:112-116`).
  2. `File.Exists(shellExtensionPath)` else `Debug.LogError($"Shell extension {shellExtensionPath} does not exists.")` (no error code) and false (`Helpers.cs:118-122`).
  3. `var regasm = new RegAsm(); var success = regasm.Register64(shellExtensionPath, true);` — SharpShell `RegAsm` helper, **Register64 with codeBase=true** (second parameter) — `/codebase` registration required because the DLL is not GAC-installed (`Helpers.cs:126-127`).
  4. Success: logs `"{path} installed and registered."` plus `regasm.StandardOutput`; returns true (`Helpers.cs:128-133`).
  5. Failure: **`Debug.LogError(errorCode: 0x05, $"{shellExtensionPath} failed to register.")`** then logs `regasm.StandardError` (also via `LogError`, no code) and returns false (`Helpers.cs:134-139`).
- `Helpers.UnregisterExtension(string shellExtensionPath)` — `Application/FileConverter/Helpers.cs:142-172`: same structure; `regasm.Unregister64(shellExtensionPath)`; on failure **`Debug.LogError(errorCode: 0x05, $"{shellExtensionPath} failed to uninstall.")`** + StandardError log (`Helpers.cs:166-170`).

At the CLI level these results are re-wrapped: `--register-shell-extension` failure → **0x0C**, `--unregister-shell-extension` failure → **0x0E** (see §2.2), i.e. both admin-privilege failure and file-not-found collapse into 0x0C/0x0E, with 0x05 recorded only when RegAsm itself failed (and only 0x05 wins if it is the first coded error — see §2.3 FirstErrorCode semantics).

### 1.3 Registry dependencies (HKCU) — the extension↔app contract

`Application/FileConverterExtension/PathHelpers.cs`:
- `FileConverterRegistryKey` = `Registry.CurrentUser.OpenSubKey(@"Software\FileConverter")`; throws `Exception("Can't retrieve file converter registry entry.")` if missing (`PathHelpers.cs:30-45`).
- `FileConverterPath` = registry value `"Path"` (string) on that key — set by the MSI: `[INSTALLFOLDER]FileConverter.exe` (`Installer/Product.wxs:168-172`) (`PathHelpers.cs:47-58`).
- `UserSettingsFilePath` = `%LOCALAPPDATA%\FileConverter\Settings.user.xml` (`PathHelpers.cs:14`).
- `DefaultSettingsFilePath` = `Settings.default.xml` next to `FileConverter.exe` (`PathHelpers.cs:16-28`).
- `GetUserDataFolderPath` = `%LOCALAPPDATA%\FileConverter`, created if missing (`PathHelpers.cs:60-74`).
- `DisplayPresetIcons` (extension-only toggle): read as string value `"DisplayPresetIcons"` under `HKCU\Software\FileConverter`; missing value or unparseable string ⇒ `false`; parsed via `bool.TryParse` (`FileConverterExtension.cs:45-62`). **No code in the app UI or installer ever writes this value** — the only touches anywhere in the repository are inside the extension itself: the property declaration `:45`, the registry read `:49`, the two `false` fallbacks `:50-58`, the snapshot into a local at `:97` and the icon assignment guard at `:159-162`. It is a hidden, manually-edited registry setting (`REG_SZ` text `"true"`/`"false"`, because the read is `GetValue(...) as string` and a non-string value casts to `null` ⇒ `false`).

### 1.4 Preset reference model (menu-side)

`Application/FileConverterExtension/ConversionPresetReference.cs` (class name is `PresetReference` despite the file name):
- XML: `[XmlRoot("ConversionPreset")] [XmlType("ConversionPreset")]`, attribute `Name` = `FullName` (`:7-8,17`).
- `FullName` setter splits on `'/'`: `Name` = last segment, `Folders` = all preceding segments (`System.Array.Resize(ref folders, folders.Length - 1)`) (`:25-34`).
- `InputTypes` = `[XmlElement] string[]` (`:38-43`). `Name`/`Folders` are `[XmlIgnore]` (`:45-57`).
- Loaded by `XmlHelpers.LoadFromFile("Settings", path, out this.presetReferences)` — the Settings XML root contains `ConversionPreset` elements whose `Name` attributes carry the full `Folder/Sub/Preset` path; `InputTypes` child elements are the lowercase extensions (`FileConverterExtension.cs:241-269`, extension `XmlHelpers.cs:12-39` with `IgnoreWhitespace=true, IgnoreComments=true`).

`LoadExtensionSettingsIfNecessary` (`FileConverterExtension.cs:241-269`):
- Cached: runs once per COM object lifetime (null-check at `:243-246`).
- If `Settings.user.xml` exists → load it; on any exception → silently swallow ("Can't handle this error in the explorer extension.") and fall through (`:248-259`).
- Else load `Settings.default.xml` (same swallow) (`:261-268`).

### 1.5 `CanShowMenu()` — visibility rule

`FileConverterExtension.cs:74-91`:
1. `RefreshExtensionCacheFromSelectedItems()` (`:189-205`): for each `SelectedItemPaths`, `Path.GetExtension(path)`; skip empty extensions; `extension.Substring(1).ToLowerInvariant()` added to a `HashSet<string> extensionCache` (distinct extensions only, no leading dot).
2. Menu is shown iff **ANY** selected extension is supported by **ANY** preset: nested loop, `presetReference.InputTypes.Contains(extension)` → `return true`; otherwise `false` (`:78-90`). (Intersection is NOT required here — one match suffices.)

### 1.6 `CreateMenu()` — full anatomy

`FileConverterExtension.cs:93-187`, WinForms `ContextMenuStrip` (SharpShell `SharpContextMenu`):

1. `RefreshPresetList()` (`:95`, body `:207-239`):
   - Rebuilds `extensionCache` (`:209`).
   - For each distinct extension × each preset: if `presetReference.InputTypes.Contains(extension)`, get-or-create a `MenuEntry` keyed by `PresetReference.FullName`, increment `ExtensionRefCount` (`:214-232`).
   - **MULTI-FILE INTERSECTION ENABLE RULE** (`:234-238`): `menuEntry.Enabled = menuEntry.ExtensionRefCount == this.extensionCache.Count;` — a preset is enabled iff it supports **every distinct extension** among the selected files. Presets that matched zero extensions are never added to `menuEntries` (they are hidden entirely, not disabled).
2. Root item: `ToolStripMenuItem { Text = "File Converter", Image = new Icon(Properties.Resources.ApplicationIcon, SystemInformation.SmallIconSize).ToBitmap() }` (`:101-105`). (String hardcoded in C#, not localized.)
3. Folder submenu tree (`:107-146`): iterate `this.menuEntries` in `RefreshPresetList` insertion order (which is extension-set × preset-file order — not preset-file order alone). For each `menuEntry.PresetReference.Folders` segment (from `'/'`-split `FullName`): `root.DropDownItems.Find(folder, false)`; if not found create `ToolStripMenuItem { Name = folder, Text = folder, Image = FolderIcon 16px bitmap }` and descend (`:117-129`). Lookup is scoped to the current parent (`root.DropDownItems`), so equal names under different parents coexist. If a found item is not a `ToolStripMenuItem` (null cast) → `break` (`:130-138`); if the walk left `root == null`, fallback re-attaches the preset directly under `fileConverterItem` (`:142-146`).
4. Zero-width-space uniquification (`:148-151`):
   ```csharp
   string uniqueSuffix = new string('\u200B', menuItemIndex); // Zero-Width Space characters
   string displayText = menuEntry.PresetReference.Name + uniqueSuffix;
   ```
   `menuItemIndex` is 1-based over all menu entries; N identical preset names get suffix runs of 1, 2, 3 through N trailing `\u200B` characters ("prevents Windows Forms menu collision while being completely invisible to users"). **Consumers of the displayed text must strip U+200B.**
5. Preset item: `Text = displayText`, `Enabled = menuEntry.Enabled`; if `DisplayPresetIcons` ⇒ `subItem.Image = PresetIcon 16px` (same generic icon for every preset — there is no per-preset icon mechanism) (`:153-162`).
6. Click wiring: `subItem.Click += (sender, args) => this.ConvertFiles(menuEntry.PresetReference.FullName);` — the **full path name** (`Folder/Preset`) is passed, matching `Settings.GetPresetFromName(FullName)` on the app side (`:165`).
7. Separator: added after the last preset **only if** `this.menuEntries.Count > 0` (`:168-171`).
8. Always-present settings item: `Text = "Configure presets..."`, `Image = SettingsIcon 16px`, click ⇒ `OpenSettings()` (`:173-182`).
9. `menu.Items.Add(fileConverterItem); return menu;` — the whole thing hangs under a single top-level "File Converter" entry (`:184-186`).

### 1.7 Execute path A — `OpenSettings()`

`FileConverterExtension.cs:271-298`:
- If `PathHelpers.FileConverterPath` empty → `MessageBox.Show("Can't retrieve the file converter executable path. You should try to reinstall the application.")`, return (`:273-277`).
- If `!File.Exists(FileConverterPath)` → `MessageBox.Show($"Can't find the file converter executable ({PathHelpers.FileConverterPath}). You should try to reinstall the application.")`, return (`:279-283`).
- `ProcessStartInfo(PathHelpers.FileConverterPath) { CreateNoWindow = false, UseShellExecute = false, RedirectStandardOutput = false }`, `Arguments = "--settings"` (built via `StringBuilder.Append("--settings")`) → `Process.Start` (`:285-297`).

### 1.8 Execute path B — `ConvertFiles(string presetName)` and the 8,000-char branch

`FileConverterExtension.cs:300-388`; constant:
```csharp
private const int MaximumProcessArgumentsLength = 8000; // https://learn.microsoft.com/en-us/troubleshoot/windows-client/shell-experience/command-line-string-limitation
```
(`:24`).

Same two guard MessageBoxes as §1.7 (`:302-312`).

Argument assembly:
- `BuildConversionPresetArgument` local function emits `--conversion-preset ` + ` "` + `presetName` + `"` — note the double space between flag and quoted value (`--conversion-preset  "Folder/Preset"`) (`:314-320`).
- Loop over `this.SelectedItemPaths`, appending ` "path"` per file (`:327-331`).
- Overflow check **after** each append: `if (stringBuilder.Length >= MaximumProcessArgumentsLength)` (`:333`):
  1. `stringBuilder.Clear(); BuildConversionPresetArgument(stringBuilder);` — restart the argument string with the preset only (`:336-337`).
  2. Temp list path: `fileListPath = Path.Combine(Path.GetTempPath(), "file-converter-input-list.txt");` then uniqueness loop `int index = 1; while (File.Exists(fileListPath)) { fileListPath = Path.Combine(Path.GetTempPath(), $"file-converter-input-list-{index}.txt"); index++; }` starting at index 1 (`:340-346`).
  3. Write **ALL** `SelectedItemPaths` (not just the prefix already appended): `File.OpenWrite` + `new StreamWriter(file)` (default encoding UTF-8 no BOM, `WriteLine` → `\r\n` line breaks on Windows), one path per line (`:348-355`).
  4. Append `--input-files ` + ` "` + `fileListPath` + `"` (again double space) and `break` (`:357-361`).

Launch and cleanup (`:365-387`):
```csharp
var processStartInfo = new ProcessStartInfo(PathHelpers.FileConverterPath)
{ CreateNoWindow = false, UseShellExecute = false, RedirectStandardOutput = false, Arguments = stringBuilder.ToString() };
Process exeProcess = Process.Start(processStartInfo);
exeProcess.EnableRaisingEvents = true;
exeProcess.Exited += (sender, args) => { if (fileListPath != null) { try { File.Delete(fileListPath); } catch { } } };
```
- The temp file is deleted **only after the conversion process exits**, best-effort with the exception swallowed.
- There is **no try/catch around `Process.Start`** — a launch failure raises an unhandled exception inside the Explorer COM server (Explorer swallows or reports the COM error); no MessageBox for this case.
- `CreateNoWindow = false` here (the WPF GUI app has no console to hide); contrast with FFmpeg child rules in §6.3.

### 1.9 Windows 11 observed mechanics

The legacy extension is a classic `IContextMenu` verb provider (SharpShell `SharpContextMenu`, 2.7.2). On Windows 11 this surfaces under the "**Show more options**" (classic context menu) branch of Explorer's new menu; the source contains no Windows 11 PackageCommandTable / `IExplorerCommand` implementation. No invented support is required for parity: reproduce the classic verb menu path only.

### 1.10 Known legacy quirks in the extension (port consciously)

- Menu order depends on `extensionCache` (HashSet) enumeration order × preset file order; not guaranteed stable across runs (C# HashSet iteration follows insertion but Add-order here derives from `SelectedItemPaths` order).
- Duplicate folder names under the same parent are shared; duplicate preset FullNames would produce two identically-named items distinguished only by the `\u200B` suffix.
- The temp-file name uniqueness check races with other Explorer instances (TOCTOU); acceptable, but the Go port keeps the `-N` suffix scheme for CLI parity.

---

## 2. CLI PROTOCOL & PROCESS CONTRACT

Entry point: `Application/FileConverter/Application.xaml.cs` (498 lines). WPF `System.Windows.Application` subclass; `ShutdownMode="OnLastWindowClose"` (`Application.xaml:10`).

### 2.1 Version constant & console attachment

- `private static readonly Version Version = new Version() { Major = 2, Minor = 2, Patch = 0 };` (`Application.xaml.cs:38-43`); exposed as `ApplicationVersion` (`:59`). `Version.ToString()` omits `.0` patch ⇒ renders **"2.2"** (`Version.cs:48-56`).
- P/Invoke `AttachConsole(ATTACH_PARENT_PROCESS)` (constant `0x0ffffffff`) executed first in `OnStartup` — "Redirect standard output to the parent process in case the application is launch from command line." (`Application.xaml.cs:52-55, 88-89`). This is the v2.0.1 fix "standard output was not activated when started from command line".
- `Diagnostics.Debug.LogInternal` writes to `Console` only for the **main thread** (white for log, red on `Console.Error` for errors) (`Diagnostics/Debug.cs:109-130`).

### 2.2 Argument parse loop — verbatim semantics

`Initialize()` (`Application.xaml.cs:218-384`):

1. Build banner log: `Diagnostics.Debug.Log("File Converter v" + ApplicationVersion.ToString() + " (32 bits)")` when compiled with `BUILD32`, else the same line ending `" (64 bits)"` (`:220-224`).
2. `args = Environment.GetCommandLineArgs()`; every arg logged as `Arg{index}: {argument}` then an empty line (`:228-237`).
3. **Zero-argument launch** (`args.Length == 1`, i.e. only the exe path): `showHelp = true; return;` — Help window only (`:239-244`).
4. Parse loop `for (index = 1; index < args.Length; index++)` (`:249-381`):
   - `if (string.IsNullOrEmpty(argument)) continue;` — empty args silently skipped (`:252-255`).
   - `if (argument.StartsWith("--"))`: `parameterTitle = argument.Substring(2).ToLowerInvariant()` (`:257-260`); switch on it:

| Flag | Behavior | Shutdown? | Error codes |
|---|---|---|---|
| `--post-install-init` | `ISettingsService.PostInstallationInitialization()`; false ⇒ LogError `0x0F` (`:264-269`) | `AskForShutdown(); return;` always (`:271-272`) | 0x0F |
| `--register-shell-extension <path>` | Consumes `args[index+1]` (index++). Missing value (`index >= args.Length - 1`) ⇒ LogError `0x0B "Invalid format."` then `break` (**continues parsing, no shutdown** — quirk, `:276-280`). Else `Helpers.RegisterShellExtension(path)`; false ⇒ `0x0C` (`:285-288`) | `AskForShutdown(); return;` (only on success path or after 0x0C) (`:290-291`) | 0x0B, 0x0C (+0x05 via Helpers) |
| `--unregister-shell-extension <path>` | Same shape with `Helpers.UnregisterExtension`; 0x0D missing value (`break` quirk), 0x0E failure (`:294-312`) | as above | 0x0D, 0x0E (+0x05 via Helpers) |
| `--version` | `Console.WriteLine(ApplicationVersion.ToString());` prints **`2.2`** | `AskForShutdown(); return;` (`:314-317`) | none |
| `--settings` | `this.showSettings = true;` then `break` (continues parsing) | no (`:319-321`) | none |
| `--conversion-preset <name>` | Missing value ⇒ `0x01` + `AskForShutdown(); return;` (`:324-329`). Else `conversionPresetName = args[index+1]; index++;` — **name is NOT lowercased**, quotes are removed by the OS argument tokenizer | no | 0x01 |
| `--input-files <txtPath>` | Missing value ⇒ `0x02` + shutdown + return (`:335-341`). Read file: `File.OpenRead` + `StreamReader`; `while (!reader.EndOfStream) filePaths.Add(reader.ReadLine());` (`:346-353`). Exception ⇒ `0x03 $"Can't read input files list: {exception}"` + shutdown + return (`:355-360`). `index++` (`:362`) | only on error | 0x02, 0x03 |
| `--verbose` | `this.verbose = true;` | no (`:365-370`) | none |
| unknown `--flag` | `Debug.LogError($"Unknown application argument: '--{parameterTitle}'.");` — **no error code**, and `return;` — aborts parsing entirely; `RunConversions` is NOT called (`:372-374`) | no explicit shutdown | none |

   - Non-flag arguments (no `--` prefix) are appended verbatim to `filePaths` (bare positional input file paths) (`:377-380`).

5. After the loop: `this.RunConversions(filePaths, conversionPresetName);` (`:383`).

### 2.3 Full error-code table (every `Debug.LogError(errorCode: 0xNN)` literal in the shipped code)

`Debug.LogError(int errorCode, string message)` — `Diagnostics/Debug.cs:87-95`:
```csharp
if (Debug.FirstErrorCode == 0) { Debug.FirstErrorCode = errorCode; }
Debug.LogError($"{message} (code 0x{errorCode:X})");
```
The `:X` format specifier renders A–F **uppercase**, so 0x0B surfaces to the user as `(code 0xB)`.
`Debug.LogError(string)` — `Debug.cs:80-85`: shows a modal `MessageBox.Show(message, "Error", OK, Error)` **and** logs `"Error: {message}"` (red, stderr on main thread). `FirstErrorCode` is public static with private setter (`Debug.cs:49-53`).

| Code | Message (verbatim template) | Site | Trigger condition | Shutdown behavior |
|---|---|---|---|---|
| **0x01** | `Invalid format. (code 0x1)` | `Application.xaml.cs:326` | `--conversion-preset` is the last argument (no value) | `AskForShutdown()` + return from parse loop |
| **0x02** | `Invalid format. (code 0x2)` | `Application.xaml.cs:338` | `--input-files` is the last argument (no value) | `AskForShutdown()` + return |
| **0x02** (reused) | `Invalid conversion preset 'NAME'. (code 0x2)` | `Application.xaml.cs:412` | `Settings.GetPresetFromName(conversionPresetName)` returned null (exact-match on `FullName`) | `AskForShutdown()` + return |
| **0x03** | `Can't read input files list: {exception} (code 0x3)` | `Application.xaml.cs:357` | Any exception while reading the temp input-list file (missing file, ACL, IO) | `AskForShutdown()` + return |
| **0x04** | `Can't load File Converter settings. The application will now shutdown, if you want to fix the problem yourself please edit or delete the file: C:\\Users\\UserName\\AppData\\Local\\FileConverter\\Settings.user.xml. (code 0x4)` | `Application.xaml.cs:391` | `settingsService.Settings == null` after load — happens when the user answers **No** to the "ErrorCantLoadSettings" Yes/No dialog in `SettingsService.Load` (`Services/SettingsService.cs:134-150`) | `AskForShutdown()` + return. Applies to **every** arg-carrying launch (including `--settings`) because `RunConversions` is always called (`:383`) |
| **0x05** | `{path} failed to register. (code 0x5)` / `{path} failed to uninstall. (code 0x5)` | `Helpers.cs:136, 168` | `RegAsm.Register64` / `RegAsm.Unregister64` returned false (RegAsm stderr logged separately without code) | Helper returns false → caller raises 0x0C / 0x0E on top |
| **0x0B** | `Invalid format. (code 0xB)` | `Application.xaml.cs:278` | `--register-shell-extension` at end of args (no path) | **`break`** — parsing continues; no shutdown (legacy quirk) |
| **0x0C** | `Failed to register shell extension {path}. (code 0xC)` | `Application.xaml.cs:287` | `Helpers.RegisterShellExtension` false (not admin, file missing, or RegAsm failure → 0x05 also logged) | `AskForShutdown()` + return |
| **0x0D** | `Invalid format. (code 0xD)` | `Application.xaml.cs:298` | `--unregister-shell-extension` at end of args | `break` quirk, parsing continues |
| **0x0E** | `Failed to unregister shell extension {path}. (code 0xE)` | `Application.xaml.cs:307` | `Helpers.UnregisterExtension` false | `AskForShutdown()` + return |
| **0x0F** | `Failed to execute post install initialization. (code 0xF)` | `Application.xaml.cs:268` | `SettingsService.PostInstallationInitialization()` false (default settings missing or unparseable, `SettingsService.cs:48-64`) | `AskForShutdown()` + return (unconditional for the flag) |

Codes **0x06–0x0A do not appear anywhere in the source** (verified by exhaustive grep `errorCode: 0x` over `Application/`). The gaps are historical/unallocated.

Error sites **without** a code (log + modal MessageBox, do not touch `FirstErrorCode`): "Can't retrieve view model locator." (`:188`), "Can't retrieve Upgrade service." (`:198`), "Unknown application argument '--{parameterTitle}'." (`:373`), `Debug.Assert` failures (`Debug.cs:64-78`; logs `"Assertion failed"` or the message), "Invalid installer path." (`:138`), "Can't find upgrade installer ({installerPath}). Try to restart the application." (`:151`), job-creation exception message re-throw (`:436`), registry save/load failures (`Registry.cs:109,131,146,167,171`), `XmlHelpers.SaveToFile` failure (`XmlHelpers.cs:25`), "Fail to execute conversion job." (`ConversionService.cs:169`), "Failure during conversion: {exception}" (`ConversionService.cs:179`), `ErrorCantFindOutputFiles` (`ConversionJob.cs:362`), settings-service load/save errors (`SettingsService.cs:56,62,174,179`), upgrade download failure (`UpgradeService.cs:248`), "Invalid types!" (`DragDropExtension.cs:41`), "Can move element in target." (`SettingsWindow.xaml.cs:274`), "File does not exists." (`SettingsViewModel.cs:606`), `ChangelogConverter` "Invalid parameter {s}" / "Invalid parameter {parameter}" (`ChangelogConverter.cs:24,35`).

### 2.4 Exit-code semantics

- `Application.AskForShutdown()` (`Application.xaml.cs:79-82`):
  ```csharp
  Application.Current.Dispatcher.BeginInvoke((Action)(() => Application.Current.Shutdown(Debug.FirstErrorCode)));
  ```
  → process exit code == `Debug.FirstErrorCode` (0 if no **coded** error occurred). Modal-less coded errors still set the code; uncoded `LogError`s do not.
- `OnExit` (`:124-168`): logs `"Exit application."`, then runs the **upgrade relaunch** logic (§4.6). Session-end path: `OnSessionEnding` sets `isSessionEnding = true` and calls `this.Shutdown()` (`:170-176`) — this suppresses the upgrade relaunch (condition `!this.isSessionEnding && upgradeService.UpgradeVersionDescription != null && upgradeService.UpgradeVersionDescription.NeedToUpgrade`, `:132`).
- Windows logon/logoff, shutdown: WPF routes to `OnSessionEnding` ⇒ no installer launch, exit code 0 (default `Shutdown()` overload).

### 2.5 Startup order inside `OnStartup` (verbatim sequence)

`Application.xaml.cs:84-122`:
1. `base.OnStartup(e)`.
2. `AttachConsole(ATTACH_PARENT_PROCESS)` (`:89`).
3. `RegisterServices()` (`:91`, body `:178-216`) — DI list:
   - `ViewModelLocator` (XAML resource key `"Locator"`, `Application.xaml:19`) → `RegisterViewModels(services)`: singletons `HelpViewModel, MainViewModel, UpgradeViewModel, SettingsViewModel, DiagnosticsViewModel` (`ViewModels/ViewModelLocator.cs:42-50`). If the resource is missing: LogError (no code) + `AskForShutdown()` (`:182-190`).
   - `UpgradeService` (XAML resource key `"Upgrade"`, `Application.xaml:20`) registered as existing singleton instance for `IUpgradeService` (`:192-200`); missing → LogError + AskForShutdown.
   - `AddSingleton<INavigationService, NavigationService>()`, `.AddSingleton<IConversionService, ConversionService>()`, `.AddSingleton<ISettingsService, SettingsService>()` (`:202-205`).
   - `Ioc.Default.ConfigureServices(services.BuildServiceProvider())` (`:207`) — CommunityToolkit.Mvvm DI.
   - Page registrations (`:211-215`, see §4.1).
4. `Initialize()` (`:93`, body `:218-384`) — argument parsing (§2.2) → settings load happens lazily on first `GetRequiredService<ISettingsService>()` (constructor calls `Load()` — `SettingsService.cs:18-23`) → `RunConversions` (§2.6).
5. Navigation (`:96-121`), flags matrix:

| showHelp | needToRunConversionThread | showSettings | verbose | Windows shown |
|---|---|---|---|---|
| ✔ | — | — | — | Help **only** (`Show(Pages.Help); return;`) (`:98-102`) |
| — | ✔ | ✗ | ✗ | Main + conversions start (`:104-111`) |
| — | ✔ | ✔ | — | Main, then Settings (both shown) (`:104-116`) |
| — | ✗ | ✔ | ✗ | Settings only |
| — | ✗ | ✗ | ✔ | Diagnostics only |
| — | ✗ | ✗ | ✗ | **No window** (e.g. `--verbose` absent, zero conversion intent: unknown-flag returns early; positional-only args without `--conversion-preset`) → app never shows a window and `RunConversions` leaves `needToRunConversionThread == false` |

Order inside OnStartup after the matrix: if `needToRunConversionThread`: `Show(Pages.Main)` → subscribe `ConversionService.ConversionJobsTerminated += ConversionService_ConversionJobsTerminated` → `conversionService.ConvertFilesAsync()` (`:104-111`).

### 2.6 `RunConversions` flow (job creation)

`Application.xaml.cs:386-442`:
1. `ISettingsService.Settings == null` → 0x04 + `AskForShutdown` + return (`:388-394`).
2. `Debug.Assert(Debug.FirstErrorCode == 0, "An error happened during the initialization.")` — logs only, does not stop execution (`:396`).
3. If `Settings.CheckUpgradeAtStartup`: subscribe `IUpgradeService.NewVersionAvailable += UpgradeService_NewVersionAvailable`, call `upgradeService.CheckForUpgrade()` **without awaiting** (fire-and-forget async) (`:398-404`).
4. If `conversionPresetName` non-empty: `conversionPreset = settingsService.Settings.GetPresetFromName(conversionPresetName)` — exact string equality against `Preset.FullName` (`Settings.cs:27-30`); null ⇒ 0x02 (`:406-416`).
5. If a preset was found: for **each** file path: `ConversionJobFactory.Create(conversionPreset, inputFilePath)` (`ConversionJobs/ConversionJobFactory.cs:7-55` — dispatch order: cda→ExtractCDA; docx/odt/doc→Word; xlsx/ods/xls→Excel; pptx/odp/ppt→PowerPoint; OutputType.Ico→Ico; OutputType.Gif→Gif; OutputType.Pdf→ImageMagick; Avif/Jpg/Png/Webp→ImageMagick; else FFMPEG), then `conversionService.RegisterConversionJob(job)` inside try/catch — an exception logs `exception.Message` (no code) and **re-throws** (`:426-438`). Set `needToRunConversionThread = true` (`:440`).

Job registration must complete **before** the Main window is constructed, because `MainViewModel` snapshots the job list exactly once (see §3.2).

### 2.7 Auto-exit countdown (`ConversionService_ConversionJobsTerminated`)

`Application.xaml.cs:452-495`, executing on the queue thread:
1. Immediately unsubscribes itself (`:454-455`).
2. If `!Settings.ExitApplicationWhenConversionsFinished` → return (`:459-462`).
3. If `this.cancelAutoExit` → return (`:464-467`).
4. **Only if `e.AllConversionsSucceed`** (`:469`): failed jobs suppress auto-exit entirely (window stays open).
5. Countdown loop:
   ```csharp
   float remainingTime = settingsService.Settings.DurationBetweenEndOfConversionsAndApplicationExit;
   while (remainingTime > 0f)
   {
       if (this.OnApplicationTerminate != null)
           this.OnApplicationTerminate.Invoke(this, new ApplicationTerminateArgs(remainingTime));
       Thread.Sleep(1000);
       remainingTime--;
       if (this.cancelAutoExit) return;
   }
   if (this.OnApplicationTerminate != null)
       this.OnApplicationTerminate.Invoke(this, new ApplicationTerminateArgs(remainingTime)); // <= 0 broadcast
   Application.AskForShutdown();
   ```
   (`:471-493`). Sequence for `Duration = 3`: events with 3, 2, 1 (each ≥1s apart via `Thread.Sleep(1000)`), final event with 0, then shutdown. `ApplicationTerminateArgs` carries `float RemainingTimeBeforeTermination` (`ApplicationTerminateArgs.cs:5-17`); `NaN` is the "user cancelled" sentinel raised by `Application.CancelAutoExit()` (`Application.xaml.cs:69-77`).

### 2.8 `CancelAutoExit()` — every call site (verified, exhaustive)

`Application.xaml.cs:69-77` sets `cancelAutoExit = true` and broadcasts `ApplicationTerminateArgs(float.NaN)`. The **only** caller is `NavigationService.Show` when displaying a page registered with `cancelAutoExit == true` (`Services/NavigationService.cs:54-58`), i.e. opening the **Settings**, **Diagnostics**, or **Upgrade** window (registration flags, §4.1).

There are **no mouse-click, mouse-wheel, key, or other raw-input handlers calling `CancelAutoExit`** — verified: `MainWindow.xaml.cs` is a 14-line constructor-only file; `grep CancelAutoExit` returns only `Application.xaml.cs:69` and `NavigationService.cs:54-57,180,189`. User-interaction cancel is therefore indirect: the user must click a main-window button (Settings/Diagnostics tile), which opens a window and thereby cancels the exit. Closing that window does not resume the countdown (`cancelAutoExit` is one-way sticky). The Go port may add pointer-input cancel (blueprint §6.5) but this is **not** legacy behavior.

### 2.9 Process-level invariants

- One process per Explorer menu click. No single-instance mechanism exists in legacy; N right-click invocations spawn N processes each with its own queue and window. (Go fixes this with Wails `SingleInstanceLock` — §6.1.)
- MSI custom actions invoke the CLI exactly as specified: `Installer/Product.wxs:17-19`:
  - `InstallShell`: `--register-shell-extension "[INSTALLFOLDER]FileConverterExtension.dll"`, `Execute="deferred" Return="check" Impersonate="no"` (elevated), scheduled `After="WriteRegistryValues"` when `NOT Installed` (`:17,33`).
  - `UninstallShell`: `--unregister-shell-extension "[INSTALLFOLDER]FileConverterExtension.dll"`, deferred, non-impersonated, scheduled `Before="RemoveRegistryValues"` when `(NOT UPGRADINGPRODUCTCODE) AND (REMOVE~="ALL")` (`:18,32`).
  - `PostInstallInit`: `--post-install-init`, `Execute="immediate"`, `After="InstallFinalize"` when `NOT Installed` (`:19,34`). `Return="check"` is **absent** here — a nonzero exit would not fail the install.
  - MSI progress strings: "Register shell extension to Windows Explorer", "Unregister shell extension from Windows Explorer", "Initialize conversion presets", "Copying new files" (`:22-25`).
- MSI identity: Product Version 2.2.0, `UpgradeCode e3ca717b-a897-418a-bbef-5c7e35c76e4b`, InstallerVersion 500, `MajorUpgrade` with `Schedule="afterInstallInitialize"`, DowngradeErrorMessage "A later version of [ProductName] is already installed. Setup will now exit." (`Installer/Product.wxs:3-8`). .NET Framework 4.8 launch condition (`:28-29`). `MSIRESTARTMANAGERCONTROL=Disable` with comment: avoids installer blocking on explorer's use of the extension DLL (`:40`). Install dir `ProgramFiles64Folder\[ProductName]` (`:52-54`). Start-menu shortcuts: "File Converter" and "File Converter Settings" (`Arguments="--settings"`) (`:65-70`). HKCU registry write: `Software\FileConverter` `Path=[INSTALLFOLDER]FileConverter.exe`, `ForceDeleteOnUninstall="yes"` (`:168-172`). Bundled binaries: `ffmpeg.exe`, `gsdll64.dll`, `gswin64c.exe`, Magick.NET trio, SharpShell.dll, Ripper.dll, yeti.mmedia.dll, WpfAnimatedGif.dll, Markdown.Xaml.dll, `Settings.default.xml`, README/CHANGELOG/LICENSE (`:74-165`); `Languages` feature component group (`:14`, satellite assemblies; component group defined by build, see below).
- `Installer/DebugInstaller.bat` (dev helper): flags `--debug|-d` → `bin\x64\Debug\FileConverter-setup.msi`, `--release|-r` → `bin\x64\Release\FileConverter-setup.msi`, `--install|-i`, `--uninstall|-u`, `--quiet|-q`; runs `msiexec /i|/x %MSI% /l*v %TEMP%\vmmsi.log [/quiet]` then `code "%TEMP%\vmmsi.log"` (opens log in VS Code). Missing target/action prints usage "Target not defined. Format: DebugInstaller.bat -install|-uninstall -release|-debug" / "Action not defined. Format: DebugInstaller.bat -install|-uninstall -release|-debug" (`Installer/DebugInstaller.bat:44-52`).
- Post-build language packaging (`FileConverter.csproj:421-429`): copies `Middleware\ffmpeg\ffmpeg.exe`, `Middleware\gs\gsdll64.dll`, `Middleware\gs\gswin64c.exe`, `Settings.default.xml` into the output dir, then two `robocopy` passes relocate every `FileConverter.resources.dll` satellite into `<output>\Languages\<culture>\` (`/CREATE /S /XD Languages /IS /IT` then `/MOVE /XL`) — this is what `Helpers.GetSupportedCultures` scans (§5.3).

---

## 3. QUEUE / CONCURRENCY SYSTEM CONTRACT (interface level)

Conversion **math** (FFmpeg args, progress parsing, qscale formulas) lives in `documentation/specifications/01_COMPRESSION_ENGINE.md`. What the UI and app lifecycle depend on is here.

### 3.1 `IConversionService` surface (complete — `Services/IConversionService.cs:9-21`)

```csharp
public interface IConversionService
{
    event System.EventHandler<ConversionJobsTerminatedEventArgs> ConversionJobsTerminated;
    ReadOnlyCollection<ConversionJob> ConversionJobs { get; }
    void ConvertFilesAsync();
    void RegisterConversionJob(ConversionJob conversionJob);
}
```
There is **no** `CancelAll`, no pause/resume, no per-job removal in the interface or the implementation (`Services/ConversionService.cs` fully inspected, 203 lines). Cancellation is per-job only, via `ConversionJob.CancelCommand` (see §3.4).

`ConversionJobsTerminatedEventArgs` — single property `bool AllConversionsSucceed` (`Services/ConversionJobsTerminatedEventArgs.cs:7-19`), computed as AND over `job.State == ConversionState.Done` for every registered job (`ConversionService.cs:147-151`).

### 3.2 Service implementation contract

`ConversionService : ObservableObject, IConversionService` (`Services/ConversionService.cs:16-201`):
- Constructor requires non-null `ISettingsService` (`:24-29`); exposes `ConversionJobs = conversionJobs.AsReadOnly()` (`:33`); reads `Settings.MaximumNumberOfSimultaneousConversions` into `numberOfConversionThread` (`:35-36`); if `<= 0`: `numberOfConversionThread = Math.Max(1, Environment.ProcessorCount / 2)` (`:38-41`). (Legacy log bug at `:41`: prints `MaximumNumberOfSimultaneousConversions` where it means `Environment.ProcessorCount` — do not replicate the message, replicate the math.)
- `RegisterConversionJob` appends to the private `List<ConversionJob>` and raises `OnPropertyChanged(nameof(ConversionJobs))` (`:53-57`). **The UI does not observe this** — see §3.3; treat "all jobs registered before `ConvertFilesAsync`" as the hard contract.
- `ConvertFilesAsync` starts the queue on a dedicated thread: `Helpers.InstantiateThread("ConversionQueueThread", this.ConvertFiles)` (`:59-63`). Thread naming utility (`Helpers.cs:234-266`): sets `Thread.Name` and copies `Settings.ApplicationLanguage` into both `CurrentCulture` and `CurrentUICulture` of the new thread (language contract §5.4).
- `ConvertFiles` (queue thread, `:65-157`):
  1. **Preparation phase**: `PrepareConversion()` on every job sequentially (input/output path resolution — contract: each job reports state; failures mark `Failed`; details in doc 01 / §4.3 of this doc for userState strings) (`:68-71`).
  2. Worker pool = `numberOfConversionThread` `Thread[]` slots; job threads are named after the job's concrete type (`Helpers.InstantiateThread(conversionJob.GetType().Name, this.ExecuteConversionJob)`) — visible in the Diagnostics tabs (`:110-111`, `:136-138 Debug.cs`).
  3. Scheduler loop (`:76-137`): each iteration computes `ConversionFlags` = OR of `StateFlags` over all `InProgress` jobs; `allJobAreFinished` = no job is `Ready` or `InProgress` → exit loop. Then it starts **at most one** job per iteration: first job with `State == Ready && CanStartConversion(flags)` placed into a free slot (slot null or thread dead). Base `CanStartConversion` (`ConversionJob.cs:209-212`) returns `(conversionFlags & ConversionFlags.CdDriveExtraction) == 0` — any running CD-extraction job (**blocks the entire pool** while active; no subclass overrides this method — verified by grep). After `jobThread.Start(conversionJob)` the loop busy-waits `while (conversionJob.State == ConversionState.Ready) { Debug.Log("Wait the launch of the conversion thread before launching any other thread."); Thread.Sleep(20); }` so the next iteration sees an updated state (`:120-124`). Each started job's `OutputFilePath` is recorded into a `StringCollection files` (deduplicated via `Contains`) for the clipboard step (`:127-130`). Loop sleeps 50 ms per iteration (`:136`).
  4. Clipboard phase: if `Settings.CopyFilesInClipboardAfterConversion && files.Count > 0` → STA thread `"CopyFilesToClipboardThread"` running `System.Windows.Forms.Clipboard.SetFileDropList(files)` (CF_HDROP); exceptions logged as plain lines "Can't copy files to the clipboard." (`:139-145`, `:183-199`).
  5. Raises `ConversionJobsTerminated(this, new ConversionJobsTerminatedEventArgs(allConversionsSucceed))` (`:147-156`).
- `ExecuteConversionJob(object)` (`:159-181`): casts parameter, `LogError("Fail to execute conversion job.")` if `State != Ready`; wraps `StartConversion()` in try/catch → `LogError($"Failure during conversion: {exception}")` (no codes — errors here do not affect exit code).
- `ConversionJob.State` setter dispatches `cancelCommand.NotifyCanExecuteChanged()` through `Application.Current.Dispatcher.Invoke` (synchronous) — every state transition marshals to the UI thread (`ConversionJobs/ConversionJob.cs:96-106`).

### 3.3 Job model consumed by the UI (`ConversionJob`, contract subset)

Observable properties (`ConversionJob.cs:59-186`): `InputFilePath`, `OutputFilePath` (index-selectable over `OutputFilePaths[]`), `State` (`ConversionState`), `UserState` (free string), `Progress` (`float`, 0..1), `StartTime` (`DateTime`), `ErrorMessage`, `CancelCommand` (`RelayCommand`), `ConversionPreset`, `StateFlags`.

`ConversionState` enum (`ConversionJobs/ConversionState.cs:5-13`): `Unknown, Ready, InProgress, Done, Failed`.
`ConversionFlags` (`ConversionJobs/ConversionFlags.cs:7-13`): `[Flags] None = 0x00, CdDriveExtraction = 0x01`.

UserState string sources (verbatim resource keys → English values):
| Assignment site | Resource key | English value |
|---|---|---|
| ctor (`ConversionJob.cs:56`) | `ConversionStatePrepareConversion` | `Prepare conversion` |
| `PrepareConversion` success (`:319`) | `ConversionStateInQueue` | `In queue` |
| `OnConversionSucceed` (`:452`) | `ConversionStateDone` | `Done` |
| `ConversionFailed` (`:467`) | `ConversionStateFailed` | `Failed` |
| Word/PPT/Excel/ImageMagick (`ConversionJob_Word.cs:89,100`, `_PowerPoint.cs:88,96`, `_Excel.cs:97,108`, `_ImageMagick.cs:128,138`) | `ConversionStateReadDocument` / `ConversionStateConversion` | `Read document` / `Conversion` |
| Gif (`ConversionJob_Gif.cs:77`) | `ConversionStateReadIntputImage` (legacy key typo "Intput") | `Read input image` |
| ExtractCDA (`ConversionJob_ExtractCDA.cs:126,174`) | `ConversionStateExtraction` / `ConversionStateConversion` | `Extraction` / `Conversion` |
| FFmpeg per pass (`ConversionJob_FFMPEG.cs:439`) | raw pass `Name` (not localized): `"Conversion"` (single-pass default, `:558-560`) or `"Indexing colors"` (gif palette pass, `:186`) | same |
| design-time ctor (`ConversionJob.cs:28`) | literal `"Design Mode"` | — |

Cancel rules (`ConversionJob.cs:370-379` + overrides):
- Base `IsCancelable() => this.State == ConversionState.InProgress` (`:201`).
- `ConversionJob_Office.cs:29`, `ConversionJob_Word.cs:31`, `ConversionJob_PowerPoint.cs:31`, `ConversionJob_Excel.cs:31`: `IsCancelable() => false` — Office-driven jobs are **never** cancellable (button renders disabled; `EnableDisableImageStyle`, §4.2).
- `ConversionJob_Gif.cs:19-25`, `ConversionJob_Ico.cs:18-24`: cascade `base.Cancel()` + cancel of both internal sub-jobs (png/gif, png/ico).
- `ConversionJob_ExtractCDA.cs:39-44`: cascade to `compressionConversionJob.Cancel()`.
- `Cancel()` no-ops if not cancelable; otherwise sets `CancelIsRequested = true` and immediately `ConversionFailed(Properties.Resources.ErrorCanceled)` ("Canceled."). Running workers poll `CancelIsRequested` to kill the child process (`ConversionJob_FFMPEG.cs:453-456`, `ConversionJob_ExtractCDA.cs:203`, `ConversionJob_ImageMagick.cs:255`).
- Failure cleanup: `OnConversionFailed` deletes every already-existing output file, logs "Can't delete file '{outputFilePath}' after conversion job failure." plus "An exception as been thrown: {exception}." on exception (`ConversionJob.cs:394-413`). Success stamps original UTC timestamps onto outputs then applies `InputPostConversionAction` (None / MoveInArchiveFolder→`ConversionArchives` folder / Delete) (`:416-453`; `ConversionArchiveFolderName` = `Properties.Resources.ConversionArchives`, `ConversionPreset/ConversionPreset.cs:238-245`; move/delete input-file rename `_TEMP` dance `ConversionJob.cs:256-267`; details in doc 01).

### 3.4 Contract the UI depends on (cross-reference doc 01)

- `Progress` is a normalized `float` in `[0, 1]` (ProgressBar `Minimum=0 Maximum=1 SmallChange=0.001` — `ConversionJobControl.xaml:44`); FFmpeg time/duration parsing feeds it (doc 01).
- Taskbar aggregation and ETA formulas in §4.2/§4.4.
- Every user-visible job string goes through `UserState`; the window title-bar never shows counts (no count label exists in v2.2).

---

## 4. WINDOW / NAVIGATION / MVVM STATE SPEC

### 4.1 `INavigationService` + `NavigationService`

Interface (`Services/INavigationService.cs:8-14`):
```csharp
void RegisterPage<T>(string pageKey, bool cancelAutoExit, bool mainWindow) where T : Window;
void Show(string pageKey);
void Close(string pageKey, bool alreadyClosing);
```
`Pages` constants (`Pages.cs:7-11`): `"Help"`, `"Main"`, `"Settings"`, `"Diagnostics"`, `"Upgrade"`.

Registrations (`Application.xaml.cs:211-215`):

| Page key | Window | cancelAutoExit | mainWindow |
|---|---|---|---|
| Help | `HelpWindow` | **false** | **true** |
| Main | `MainWindow` | **false** | **true** |
| Settings | `SettingsWindow` | **true** | **true** |
| Diagnostics | `DiagnosticsWindow` | **true** | **false** |
| Upgrade | `UpgradeWindow` | **true** | **false** |

Show semantics (`NavigationService.cs:26-62`): lock dictionary; unknown key → `ArgumentException("No such page: {key}.")`; **idempotent per page key** (if `pageInfo.Showed` → return; each key maps to exactly one live window — the "singleton while visible" flag, instances persist across show/close and are re-created only when `Instance == null || !Instance.IsLoaded` `:43-46`); sets `Showed = true`; `numberOfPageShowed++`; if `CancelAutoExit` flag → `Application.Current as Application`?.`CancelAutoExit()` (`:54-58`); `Instance.Show()`.

Close semantics (`:64-130`): unknown key → `ArgumentNullException`/`ArgumentException`; if not `Showed` return; `Showed = false`; **closing a `mainWindow` page first cascades `CloseSecondaryWindowsIfThereIsNoOtherMainWindowShowed()`** (`:90-93`, body `:152-174`: if any other shown page has `MainWindow == true` → keep secondary windows; else close every other shown page); `alreadyClosing == false` → `Instance.Close()` (the XAML `Closing` event triggers `CloseCommand` with `CancelEventArgs`, and the commands pass `args != null` as `alreadyClosing` to avoid recursion — `MainViewModel.cs:104-108`, `SettingsViewModel.cs:460-467`, `HelpViewModel.cs:41-45`, `UpgradeViewModel.cs:87-91`, `DiagnosticsViewModel.cs:41-45`); `numberOfPageShowed--`; when it reaches **0**: read `IUpgradeService`; `upgradeInProgress = UpgradeVersionDescription != null && NeedToUpgrade && !InstallerDownloadDone` (`:105-108`); if upgrading in progress and the closed page was **Upgrade** → `upgradeService.CancelUpgrade()` + `Application.AskForShutdown()`; else (another page closed while upgrade pending) → **re-show the Upgrade window** and log "There is an upgrade in progress, display the upgrade window." (`:110-123`); else → `Application.AskForShutdown()` (`:126`).

`Window` title on all windows except Upgrade: `ApplicationVersionToApplicationName` converter on `Application.ApplicationVersion` → `"File Converter v2.2"` (`ValueConverters/ApplicationVersionToApplicationName.cs:13-21`; used `MainWindow.xaml:22-24`, `SettingsWindow.xaml:208-210`, `DiagnosticsWindow.xaml:18-20`, `HelpWindow.xaml:20-22`). `UpgradeWindow.Title = Resources.UpgradeWindowTitle` ("File Converter Updates") (`UpgradeWindow.xaml:9`).

Window geometry/style table:

| Window | Size | Min | Extras | Source |
|---|---|---|---|---|
| MainWindow | `Height=500 Width=950` | `MinHeight=480 MinWidth=640` | `WindowStartupLocation=CenterScreen`, app icon | `MainWindow.xaml:11` |
| SettingsWindow | `Width=1050 Height=700` | `MinWidth=800 MinHeight=600` | CenterScreen, app icon | `SettingsWindow.xaml:13-15` |
| DiagnosticsWindow | `Height=600 Width=800` | — | app icon (no CenterScreen declared) | `DiagnosticsWindow.xaml:11` |
| HelpWindow | `Width=1000 Height=880` | — | `WindowStyle=ToolWindow ResizeMode=NoResize`, CenterScreen | `HelpWindow.xaml:10-11` |
| UpgradeWindow | `Height=450 Width=450` | `MinHeight=300 MinWidth=450` | `WindowStyle=ToolWindow`, CenterScreen | `UpgradeWindow.xaml:11-12` |

All windows get `Background = Window_BackgroundBrush (#FCF8F6)` via implicit `Style TargetType="{x:Type Window}"` (`Views/Resources/CustomStyles.xaml:170-172`, `Views/Resources/Colors.xaml:27`). Each window declares a `Closing → CloseCommand(PassEventArgsToCommand=True)` interaction trigger (MainWindow.xaml:13-17, SettingsWindow.xaml:18-22, DiagnosticsWindow.xaml:13-17, HelpWindow.xaml:13-17, UpgradeWindow.xaml:15-18).

`ViewModelLocator` exposes `Help/Main/Upgrade/Settings/Diagnostics` properties resolving `Ioc.Default.GetRequiredService<T>()`; each window binds `DataContext="{Binding <VM>, Source={StaticResource Locator}}"` (`ViewModels/ViewModelLocator.cs:32-40`). All five view models are **singletons** — the Settings VM is built once per process (quirk, §4.5.6).

### 4.2 MainWindow + ConversionJobControl (job row anatomy)

MainWindow layout (`Views/MainWindow.xaml`):
- `TaskbarItemInfo` bound: `ProgressState = ConversionJobs | ConversionJobsToProgressState`, `ProgressValue = ConversionJobs | ConversionJobsToProgressValue` (`:25-29`).
- Header row (height 64): `Label Resources.ConversionQueueTitle` ("Files to convert", bold 18) docked left; `Label InformationMessage` right-aligned (auto-exit countdown text) (`:44-47`); two 48px `TileButton`s: Diagnostics (icon `Resources/LogIcon.png`, tooltip `DiagnosticsButtonTooltip` "Logs", command `ShowDiagnosticsCommand`) and Settings (icon `SettingsIcon.ico`, tooltip "Settings", `ShowSettingsCommand`) (`:48-53`; commands → `NavigationService.Show(Pages.Diagnostics / Pages.Settings)` — `MainViewModel.cs:65-89`; opening either one **cancels the auto-exit** via §4.1).
- Body: `ScrollViewer CanContentScroll="True"` + **`ItemsControl`** of `ConversionJobControl` (Margin 5 each) (`:56-64`). Legacy uses a non-virtualizing ItemsControl — the 500+ file performance requirement is met only accidentally; the Go port mandates virtualization (§6.6).
- `MainViewModel.ConversionJob_PropertyChanged` re-raises `OnPropertyChanged(nameof(ConversionJobs))` whenever any job's `State` or `Progress` changes (`MainViewModel.cs:110-118`), which re-evaluates both taskbar converters over the whole collection. Job list = `new ObservableCollection<ConversionJob>(conversionService.ConversionJobs)` snapshot taken at VM construction (`:33-34`); the VM does not subscribe to service collection changes → **all `RegisterConversionJob` calls must precede `Show(Pages.Main)`** (guaranteed by §2.5/2.6 ordering).

Job row (`Controls/ConversionJobControl.xaml`, DataContext = a `ConversionJob`):
```
Border (Background = State → ConversionStateToBrush parameter "Background", CornerRadius 8)
 Grid columns: * | 64
  Row0 Col0 (2.5* min 300): TextBlock Text = {Binding OutputFilePath}  Bold (#DD000000)   ← header is the OUTPUT path
  Row1 Col0: WrapPanel [ TextBlock Resources.ConvertedFrom ("Converted from") italic #AA000000 11px ]
                        [ TextBlock Text = {Binding InputFilePath} same style ]           ← ellipsis strategy: none (no TextTrimming set; full paths wrap to available width)
           TextBlock {Binding ErrorMessage} (Foreground = State→ConversionStateToBrush "Foreground") 14px
  Row0 Col1 (* min 100): TextBlock {Binding UserState} Bold, foreground state-colored
  Row1 Col1: ProgressBar Min 0 / Max 1 / SmallChange 0.001 / LargeChange 0.1, Value {Binding Progress, OneWay}, foreground state-colored
             TextBlock = MultiBinding(ConversionJobToEstimatedRemainingDuration; State, StartTime, Progress)
  Column 2 (64px): Button 57px, Visible only when State == "InProgress" (EnumEqualsToVisibility),
                   Command {Binding CancelCommand}, Tooltip Resources.CancelJobTooltip ("Cancel"), icon CancelIcon.png 48px with EnableDisableImageStyle
                   Image SuccessIcon.png — Visible only when State == "Done"
                   Image FailIcon.png   — Visible only when State == "Failed"
```
(`ConversionJobControl.xaml:14-66`.) The `EnumEqualsToVisibility` converter group (`ValueToString → EqualsConverter → BoolToVisibility`, `Application.xaml:61-65`) with parameter `"|InProgress|Collapsed"` / `"|Done|Collapsed"` / `"|Failed|Collapsed"` splits parameters on `'|'` (group contract: parameter count must equal converter count — `ValueConverters/Generic/ValueConverterGroup.cs:27-31`). Because `CancelCommand.CanExecute == IsCancelable()`, Office jobs show a **visible but disabled** cancel button while `InProgress` (greyed via `EnableDisableImageStyle`, `CustomStyles.xaml:5`).

**ConversionStateToBrush color table** (`ValueConverters/ConversionStateToBrush.cs:13-24` looks up `Application.Current.Resources[$"{state}{parameter}Brush"]`; hex values from `Views/Resources/Colors.xaml:73-83` + `:12-25`):

| State | Foreground (text/bar) | hex | Background (row) | hex |
|---|---|---|---|---|
| Unknown | LighterForegroundColor | `#808080` | DarkBackgroundColor | `#E0E0E0` |
| Ready | DarkForegroundColor | `#202020` | DarkBackgroundColor | `#E0E0E0` |
| InProgress | PendingForegroundColor | `#E9AB01` | PendingBackgroundColor | `#FFF3D1` |
| Done | SuccessForegroundColor | `#0EAF80` | SuccessBackgroundColor | `#BFFAE8` |
| Failed | ErrorForegroundColor | `#E91101` | ErrorBackgroundColor | `#FFD4D1` |

Palette anchors (Colors.xaml): MainLighter `#CCE4F7`, MainLight `#76C8FE`, Main `#0171BB`, MainDark `#004B82`, MainDarker `#074078`, Light `#4D4D4D`, Accent `#BC0D01`, Background `#FFFFFF`, Window `#FCF8F6`, Control border `#D0D0D0`, Button bg `#FDFDFD`, Button hover `#E0EEF9`, TileButton hover `#F3EFED` / border `#D3D0CE` (`Views/Resources/Colors.xaml:4-32`).

**ETA formula (verbatim, `ValueConverters/ConversionJobToEstimatedRemainingDuration.cs:13-45`)**:
```csharp
if (values.Length != 3) return string.Empty;
ConversionState state = (ConversionState)values[0];
DateTime startTime = (DateTime)values[1];
float progress = (float)values[2];
if (progress <= 0f) return string.Empty;
if (state == ConversionState.Unknown || state == ConversionState.Ready ||
    state == ConversionState.Failed || state == ConversionState.Done) return string.Empty;
TimeSpan elapsedTime = DateTime.Now - startTime;
if (elapsedTime.TotalSeconds < 10f) return string.Empty;
double remainingTimeInSeconds = (1 - progress) * elapsedTime.TotalSeconds / progress;
TimeSpan remainingTime = TimeSpan.FromSeconds(Math.Floor(remainingTimeInSeconds));
return "~" + remainingTime.ToString("g");
```
Guards: no ETA before progress leaves 0; only while `InProgress`; hidden for the first 10 seconds after `StartTime`; linear extrapolation, floor to whole seconds; displayed as `~{TimeSpan:g}`. The "Preparing" wording from the task brief corresponds to the resource string `ConversionStatePrepareConversion` = **"Prepare conversion"** (§3.3) shown via `UserState`, not the ETA label; the ETA label itself is empty during preparation.

**Taskbar progress aggregation (verbatim)**:
- `ConversionJobsToProgressValue.cs:15-33`: non-collection → `TaskbarItemProgressState.None` (returned as value though target is double — legacy quirk); otherwise `sum(job.Progress) / jobCount`, `0f` when empty. → **arithmetic mean of all job progresses**.
- `ConversionJobsToProgressState.cs:15-41`: iterate jobs, **first terminal observation wins**: `Failed` → `Error` (break); `InProgress` → `Normal` (break); no match → `None`. (Done-only queues report `None`.)

**Auto-exit countdown UI** (`MainViewModel.cs:120-143`, strings §5.2):
- `NaN` payload → `InformationMessage = ""` (cleared on user cancel).
- `int remaingingSeconds = (int)eventArgs.RemainingTimeBeforeTermination;` (legacy typo in local name).
- `>= 2` → `string.Format(ApplicationWillTerminateInMultipleSeconds, n)` → "The application will automatically terminate in {0} seconds."
- `== 1` → `ApplicationWillTerminateInOneSecond` → "The application will automatically terminate in 1 second."
- `<= 0` → `ApplicationIsTerminating` → "The application is terminating."
Events arrive on the queue thread (WPF marshals simple property notifications); slider bound to `DurationBetweenEndOfConversionsAndApplicationExit`: `Minimum=0 Maximum=10 SmallChange=0.1 IsSnapToTickEnabled TickFrequency=0.1`, label via `DoubleToTimeString` → `{value:0.#} second{(value >= 2 ? "s" : "")}` (Generic `DoubleToTimeString.cs:20`; `SettingsWindow.xaml:392-396`).

`Application` fields (all instance bools, `Application.xaml.cs:45-50`): `needToRunConversionThread`, `cancelAutoExit`, `isSessionEnding`, `verbose`, `showSettings`, `showHelp`.

### 4.3 SettingsWindow structure

Three tabs (`SettingsWindow.xaml:233-493`): **"Conversion Presets"** / **"Application"** / **"About"**; header icon via `IcoFileSizeSelector` at 96px + label `Resources.Settings`; bottom-right `Save` button bound `SaveCommand` (`:495-496`).

**Tab 1 — preset tree** (`:244-355`):
- `TreeView PresetTreeView` bound `PresetsRootFolder.Children`, `AllowDrop=True`, attached `views:DragDropExtension.ScrollOnDragDrop="True"`, item style: always expanded (`IsExpanded=True`), error highlight `DataTrigger HasError→Background=ErrorForegroundBrush (#E91101)` (`:269-291`).
- Folder node template: 24px folder icon (IcoFileSizeSelector 48), name DemiBold 14. Preset node template: plain TextBlock 12 (`:257-267`).
- Two-way SelectedItem via `TreeViewSelectionBehavior` (`Views/BindableSelectedItemBehavior.cs:10-198`: attaches to TreeView, syncs `SelectedItem` DP both ways, `HierarchyPredicate` = `SettingsViewModel.PresetsHierarchyPredicate` — preset nodes can never be treated as parents (`SettingsViewModel.cs:291-302`), `ExpandSelected=False`).
- Context menu items (all with 48px-res-selected icons; `ContextMenu:` `:298-338`): `CreateANewFolder` → CreateFolderCommand; `AddNewPreset` → AddNewPresetCommand; `DuplicatePreset` → DuplicatePresetCommand; separator; `ImportPresets` → ImportPresetCommand; `ExportSelectedPresets` → ExportPresetCommand; separator; `RemoveSelectedPreset` → RemoveSelectedPresetCommand. Keyboard: `Delete` key → RemoveSelectedPresetCommand (`:340-342`).
- Help hyperlink under the tree → `https://github.com/Tichau/FileConverter/wiki/How-to-create-a-new-custom-preset%3F` (`:345-347`).

**Tree edit rules (verbatim from `SettingsViewModel.cs`)**:
- New preset (`AddNewPreset(false)` → `:537-591`): parent = selected folder, else parent of selected item, else root; inserted **after** the selected sibling (`IndexOf(SelectedItem)+1`, end-of-list when nothing selected) (`:539-557`); name = `DefaultPresetName` ("New preset"), uniquified among siblings' `ShortName` as `"New preset (2)"`, `"New preset (3)"`, incrementing until unique (`:559-566`); fresh preset = `new ConversionPreset(presetName, OutputType.Mkv, new string[0])` (defaults: Mkv output, no input extensions) (`:576`).
- Duplicate (`duplicate == true`, enabled iff `SelectedPreset != null`, `:532-535`): copy-ctor `new ConversionPreset(presetName, this.SelectedPreset.Preset)` (inherits folder path, output type, settings dict, template, input types — `ConversionPreset/ConversionPreset.cs:42-66`).
- New folder (`CreateFolder` → `:488-530`): same parent/insertion rules; name = `DefaultFolderName` ("New folder"), uniquified `"New folder (2)"`; fires `OnFolderCreated` → code-behind focuses + select-all the folder-name TextBox (`SettingsWindow.xaml.cs:52-57, 349-357`); presets: `OnPresetCreated` → focus preset name TextBox (`:45-50, 339-347`).
- Delete (`RemoveSelectedPreset` → `:688-698`; CanExecute = `SelectedItem != null`): unhook PropertyChanged, remove from parent, clear selection. **There is NO special protection for `IsDefaultSettings` presets in the UI** — default-bundled presets (`IsDefaultSettings="true"` markers in `Settings.default.xml`, e.g. `:4`) can be deleted/renamed exactly like custom ones; the only consequence is that post-install init re-adds missing defaults (`SettingsService.cs:89-103`). (The brief's "restrictions for external/default presets" do not exist as remove-blockers in v2.2.0 — verified by reading every CanExecute predicate.)
- Rename validation (`ViewModels/PresetNode.cs:72-108`): name must be non-empty ("The preset name can't be empty."), must not contain ';' or '/' (`"The preset name can't contains the character ';'."`, `"'/'."`), must be unique among siblings ("The preset name is already used."). Root folder (Parent == null) skips validation (`:50-54`). Error rows: `HasError` → red background; Save disabled while `IDataErrorInfo.Error` non-empty anywhere in the tree (recursive check `SettingsViewModel.cs:304-366`, CanSave `:469-472`).
- Template validation (`PresetNode.cs:166-226`): sample path generated via `GenerateOutputFilePath(Resources.OutputFileNameTemplateSample ("C:\Music\Artist\Album\Song.wav"), 1, 3)`; errors: "The output filename template must produce a non empty result.", missing drive → "The output filename template must define a root (for example c:\\, use (p) to use the input file path).", empty file name → "The output file name must not be empty (use (f) to use the name of the input file).", invalid filename chars → "The output file name must not contains the character '{c}'.", directory problems → "The output directory name must not be empty (use (d0), (d1), ... to use the name of the parent directories of the input file)." / per-char variant, catch-all "The output filename template is invalid". (Hardcoded English — not localized. These five+ strings do not come from Resources.resx.)
- Save (`:474-486`): recompute `ParentFoldersNames` by DFS over the tree and refill `settings.ConversionPresets` (`:434-458`), `ISettingsService.SaveSettings()` (temp-file write: `Settings.temp.xml` then `File.Copy` overwrite + delete temp — `SettingsService.cs:186-203`), then `Close(Pages.Settings, false)`.
- Close without save (`:460-467`): `ISettingsService.RevertSettings()` (reload `Settings` from disk) then close. **Legacy quirk**: `SettingsViewModel` is a singleton built once; `RevertSettings` swaps the *service's* reference (`SettingsService.cs:112-116`), while the VM keeps the old (dirty) instance and the tree is not rebuilt — reopening Settings can display reverted-away edits. The Go port must rebuild VM state on each open.

**Drag & drop re-parenting (`SettingsWindow.xaml.cs:68-290`)**:
- MouseDown on a TreeViewItem selects it and arms `dragInProgress` only for the left button (`:68-81`); MouseUp disarms (`:83-86`). MouseMove while armed starts `DragDrop.DoDragDrop` with `DataObject.SetData("DragSource", nodeToDrag)` in Move mode (`:88-97`); after a successful move the old parent node is expanded and the moved node re-selected (`:98-109`).
- Drop-target zone math (`TryComputeDropTarget :171-226`), relative Y inside the hovered item:
  - Target is a folder and **expanded**: upper half → `Before`, lower half → `In` (`:183-192`).
  - Target is a folder and **collapsed**: thirds — <1/3 → `Before`, <2/3 → `In`, else `After` (`:196-208`).
  - Target is a preset: upper half → `Before`, lower half → `After` (`:212-220`).
  - Drop is refused unless target != null and `CheckDropTarget` (`:228-248`): walking up the target's parent chain must never hit the dragged node — i.e. **a folder cannot be dropped into its own descendant** (no self-nesting); a preset can be dropped next to/inside any folder; dropping onto itself passes `CheckDropTarget` but MoveItem re-inserts at the same position harmlessly.
  - Visual feedback via `HighlightedItem` data + BorderThickness: Before → top border (0,2,0,0); In → full border (2,2,2,2); After → bottom border (0,0,0,2); reset to 0 on leave/drop (`DragOver :118-153`).
- `MoveItem` (`:250-290`): Before → insert at target's index in target's parent; In → only for `PresetFolderNode` targets, `Children.Insert(0, node)` (dropped node becomes **first child**), else `Debug.LogError("Can move element in target.")` (verbatim legacy grammar bug); After → index+1. Parent pointer updated.
- `DragDropExtension.cs` (attached property on the TreeView): auto-scroll during drag — when cursor is within 60px of the top/bottom of the container, `ScrollToVerticalOffset(±20)` on every PreviewDragOver (`:60-87`; constants `Tolerance = 60`, `Offset = 20`).

**Import / export XML wiring (`SettingsViewModel.cs:593-681`)**:
- Import: `OpenFileDialog { Title = "Import presets", Filter = "Preset file (*.xml)|*.xml", InitialDirectory = ImportDirectoryPath }`; on OK: existence check → `Debug.LogError("File does not exists.")`; remembers directory into `ImportDirectoryPath` (backed by the file-based `Registry` key `"ImportInitialFolder"`, default = MyDocuments, invalid → MyDocuments — `:320-343`); `XmlHelpers.LoadFromFile("Presets", file, out List<ConversionPreset>)` (root element `<Presets>` — doc 02); each preset's `ParentFoldersNames` folders are created on demand under root (`CreateFolderNode`), imported nodes get the NodePropertyChanged hook; the first newly created node is selected (`:618-647`). No deduplication against existing names — duplicates possible (validation flags them red instead).
- Export: `SaveFileDialog { Title = "Export selected preset or folder", Filter = "Preset file (*.xml)|*.xml", InitialDirectory = ImportDirectoryPath }`; appends `.xml` if missing; recomputes FullName hierarchy first (`:673-674`); recursively collects presets from the selected node (folder → all descendants — `FillWithPresetsRecursively :725-738`); `XmlHelpers.SaveToFile("Presets", path, presets)` (indented 4 spaces — `FileConverterExtension/XmlHelpers.cs:62-66`). CanExecute: `SelectedItem != null` (`:683-686`).
- Both hardcoded dialog titles/filters in English (not localized).

**Right pane — inspector templates** (`:32-205`): ContentControl with `SettingsSelectorStyle`: default `NoPresetSelectedTemplate` (centered label `Resources.NoPresetSelected` "No preset selected"); `SelectedFolder` non-null → `FolderSelectedTemplate` (GroupBox `PresetFolder`, folder name TextBox); `SelectedPreset` non-null → `PresetSelectedTemplate` (`ValueConverters/Generic/EqualsConverter.cs:13-19`: returns `parameter == null` when value null — combined with `Value="False"` triggers, the templates toggle on non-null selection).
Preset inspector (`:58-192`):
- Left column (2.5*): `Preset Name` TextBox (2-way, ValidatesOnDataErrors, focus hook); GroupBox `Output format`: ComboBox over `OutputTypes` — **exactly 16 entries built in this literal order** (`SettingsViewModel.cs:74-91`): `Ogg, Mp3, Aac, Flac, Wav, Mkv, Mp4, Ogv, Webm, Avi, Png, Jpg, Webp, Ico, Gif, Pdf`. **`OutputType.Avif` is deliberately/accidentally MISSING from that list** — the engine, the factory (`ConversionJobFactory.cs:46-52`), the default-seeder (`ConversionPreset.cs:507-513`) and the shipped catalog (`To Avif`, `docs/02` § 3.2 row 25) all support it, but no code adds it to the dropdown. Consequence, reproduced from the two converters involved: `OutputTypeEnumToViewModel.Convert` returns `null` for `Avif` (no matching row, `ValueConverters/OutputTypeEnumToViewModel.cs:27-28`) so the combo shows empty for the `To Avif` preset, and `ConvertBack` maps a null selection to `OutputType.None` (`:31-40`) — meaning **saving the `To Avif` preset from the legacy UI silently converts it to `OutputType.None`**, which then throws `Missing default settings for type None` at the next load and `NotImplementedException` in the ffmpeg argument builder. Group headers via `ObjectToLocalizedString` resolving to keys `StringAudioName`, `StringVideoName`, `StringImageName`, `StringAnimatedImageName`, `StringDocumentName`, `StringMiscName` — `ValueConverters/Generic/ObjectToLocalizedString.cs:18-30`: key = `"{TypeName}{Value}Name"` with spaces removed, and **if the resource is missing it returns the key itself as the visible text** (`:25-28`); `SelectedItem = Preset.OutputType` through `OutputTypeEnumToViewModel`. Then `Separator`, then the `ConversionSettingsSelectorStyle` ContentControl (§ 4.4 matrix), then the template editor block: `File name template` TextBox (tooltip `OutputFilePathTemplateHelp`, live sample via `FileNameConverter` MultiBinding (sample input `Resources.OutputFileNameTemplateSample` × OutputType × template → `PathHelpers.GenerateFilePathFromTemplate(inputFilePath, outputFileExtension, outputFileTemplate, 1, 3)` — `ValueConverters/FileNameConverter.cs:23-27`), rows "Input example"/"Output", hyperlink → `https://github.com/Tichau/FileConverter/wiki/Output-file-path-template` (`:105-135`). **Port decision (`docs/00` § 5.2/§ 7.2): the Go `ExtensionMatrix`/output-type combo lists all 17 real types including `Avif`, and an unselectable/unknown value must never coerce to `None` — it keeps the stored type.** This is one of the intentional fixes, not a parity break: the legacy list omits a type the engine supports and the catalog ships.
- Right column (`Input formats` GroupBox, `:141-189`): TreeView `InputTypesTreeView` over `InputCategories`, always expanded; **category checkbox `IsThreeState=True`** bound `InputExtensionCategory.IsChecked` (`ViewModels/InputExtensionCategory.cs:61-118`): `true` iff all member extensions checked, `false` iff none, `null` (indeterminate) otherwise; setting to `true` adds every extension of the category, any other value (`false` or `null`) removes them all, then refreshes each child's `IsChecked`. Leaf checkboxes bound `InputExtension.IsChecked` (`ViewModels/InputExtension.cs:84-114`): get/set through `SelectedPreset.Preset.InputTypes.Contains/Add/Remove(name.ToLowerInvariant())`. Categories shown are **filtered by the selected preset's output type**: `SettingsViewModel.InputCategories` yields only categories where `Helpers.IsOutputTypeCompatibleWithCategory(SelectedPreset.Preset.OutputType, category.Name)` (`SettingsViewModel.cs:100-118`), re-evaluated when `OutputType` changes (`:368-376`). Compatibility table (`Helpers.cs:192-232`): Misc always tolerated (`:194-198`); Aac/Flac/Mp3/Ogg/Wav ← Audio|Video; Avi/Mkv/Mp4/Ogv/Webm ← Video|Animated Image; Avif/Ico/Jpg/Png/Webp ← Image|Document|Animated Image; Gif ← Image|Video|Animated Image; Pdf ← Image|Document; default → false. Additionally, when the OutputType property is set, `ConversionPreset.CoerceInputTypes()` **silently removes** already-checked incompatible extensions (`ConversionPreset.cs:137-134 setter → 392-409`). So "selecting an output type filters the input list" = hidden categories + coerced (pruned) checks.
- `ActionWhenConversionSucceedTitle` label (tooltip `ActionWhenConversionSucceedDescription`) + ComboBox over `InputPostConversionActions` = `[None, MoveInArchiveFolder, Delete]` rendered via `ObjectToLocalizedString` → keys `InputPostConversionActionNoneName/DeleteName/MoveInArchiveFolderName` ("None", "Delete", "Move in an archive folder") (`SettingsViewModel.cs:120-125`; `SettingsWindow.xaml:175-183`); hyperlink → `https://github.com/Tichau/FileConverter/wiki/Input-file-post-conversion-actions` (`:185-187`).
- Office availability coloring: each extension leaf checks `Helpers.GetOfficeApplicationCompatibleWithExtension(name)`; if Office is required but not installed (`HKCU/HKLM `Software\Microsoft\Windows\CurrentVersion\App Paths\{winword|powerpnt|excel}.exe`` probe — `Helpers.cs:275-319`), foreground switches to error brush `Color.FromRgb(255, 65, 0)` = `#FF4100` and ToolTip = `ErrorMicrosoftWordIsNotAvailable` / `ErrorMicrosoftPowerPointIsNotAvailable` / `ErrorMicrosoftExcelIsNotAvailable` (`InputExtension.cs:14-48`; default brush `#000000`).

**Tab 2 — Application (global settings)** (`SettingsWindow.xaml:358-414`) — all rows verified present:
1. `Language` → ComboBox `SupportedCultures` (= `Helpers.GetSupportedCultures().ToArray()`, `SettingsViewModel.cs:94`), `SelectedValue = Settings.ApplicationLanguage`, display via `CultureInfoToStringConverter` (NativeName, first letter capitalized in that culture; fallback `.Name` — `ValueConverters/Generic/CultureInfoToStringConverter.cs:11-31`).
2. `Maximum number of simultaneous conversions` → Slider `Minimum=1 Maximum=16 SmallChange=1 Ticks BottomRight AutoToolTip TopLeft` (int-valued).
3. `Automatically exit when all conversions finished` → CheckBox (`ExitApplicationWhenConversionsFinished`).
4. `Waiting duration before application exit` → Slider 0–10 step 0.1 (above) — **Visibility bound to row 3's checkbox** via `BoolToVisibility(Collapsed)`.
5. `Automatically check for updates when File Converter starts` → CheckBox (`CheckUpgradeAtStartup`).
6. `Copy files in clipboard after conversion` → CheckBox (`CopyFilesInClipboardAfterConversion`).
7. `Hardware acceleration mode` → ComboBox over `HardwareAccelerationModes` = `[Off, CUDA, AMF]` (`SettingsViewModel.cs:50`; enum `Helpers.HardwareAccelerationMode` — `Helpers.cs:355-360`), labels via `HardwareAccelerationModeToString` → `HardwareAccelerationModeOffName` "Off", `HardwareAccelerationModeCUDAName` "CUDA (Nvidia)", `HardwareAccelerationModeAMFName` "Advanced Media Framework (AMD)" (`ValueConverters/HardwareAccelerationModeToString.cs:13-21`). Stored as `Settings.HardwareAccelerationMode` (`Settings.cs:226-239`, default `Off` `:25`).
**`DisplayPresetIcons` has no Settings-UI row** — registry-only (§1.3). Resource catalog also defines unused `HardwareAccelerationModeD3D11Name` "Direct3D 11", `HardwareAccelerationModeDXVA2Name` "Direct3D 9/DXVA2", `HardwareAccelerationModeOpenCLName` "OpenCL", `HardwareAccelerationModeVulkanName` "Vulkan" (no enum members `D3D11/DXVA2/OpenCL/Vulkan` exist in `Helpers.HardwareAccelerationMode`).

**Tab 3 — About** (`:417-492`): 28px "File Converter v2.2" label; `FlowDocumentScrollViewer` rendering `UpgradeVersionDescription.ChangeLog` through `ChangelogToMarkdown` group (`ChangelogConverter` with parameter `True|` prepends `LicenceHeader1`, `LicenceHeader2`, `LicenceHeader3` + blank lines, then the markdown → `Markdown.Xaml` renderer; note the trailing `|` = 2-parameter group — `SettingsWindow.xaml:438-440`, `ChangelogConverter.cs:41-46`); "See change log ..." hyperlink (`SeeChangeLog`, verbatim value ends with three dots) → `GetChangeLogContentCommand` → `IUpgradeService.DownloadChangeLog()` + hide link (`SettingsViewModel.cs:383-388`); `DownloadingChangeLog` placeholder string "###Downloading change log ..." set at download start (`UpgradeService.cs:103`); 256px app icon; donation row: italic `DonateDescription` + `IconButton` (custom templated Button with `IconSource/MouseOverBrush/PressedBrush` DPs — `Controls/IconButton.cs:9-37`, template `CustomStyles.xaml:103+`) labelled `DonateButtonTitle` → PayPal URL `https://www.paypal.com/cgi-bin/webscr?cmd=_donations&business=3BDWQTYTTA3D8&item_name=File+Converter+Donations&currency_code=EUR`; four tile buttons GitHub (`https://github.com/Tichau/FileConverter/?from=about`, tooltip GitHubButtonDescription), Issues (`https://github.com/Tichau/FileConverter/issues?from=about`, IssueButtonDescription), Wiki (`https://github.com/Tichau/FileConverter/wiki?from=about`, DocumentationButtonDescription), Website (`https://file-converter.io?from=about`, tooltip resource `WebsiteButtonDescription` = "Open File Converter website", `SettingsWindow.xaml:481-482`); copyright line literal `"Copyright @ 2026, Adrien Allard. All right reserved."` (hardcoded, `:490`). All links go through `OpenUrlCommand = new RelayCommand<string>(url => Process.Start(url))` (`SettingsViewModel.cs:61`).

### 4.4 Settings inspector: dynamic visibility matrix (per OutputType)

Template selection `OutputTypeSelectorStyle` (`Views/Resources/ConversionPresetTemplates.xaml:618-664`): Aac→`AacSettingsDataTemplate`, Avi→Avi, Flac→Flac, Gif→Gif, Jpg→Jpg, Mkv→Mkv, **Mp4→(reuses MkvSettingsDataTemplate)**, Ogg→Ogg, Ogv→Ogv, Png→Png, Wav→Wav, Webm→Webm, **Webp→(reuses JpgSettingsDataTemplate)**, default (`None`, **Ico**, **Pdf**, **Avif**) → `EmptyDataTemplate` (`:54-56`, empty StackPanel). Wrapping selector `ConversionSettingsSelectorStyle` (`:703-710`): default `EmptyCustomSettingsDataTemplate` (just the per-type template); **if `Settings.ContainsKey("EnableFFMPEGCustomCommand")`** (`ConversionSettingsRelevant`, `ValueConverters/ConversionSettingsRelevant.cs:11-32`) → `CustomSettingsDataTemplate` (`:666-697`): checkbox "Advanced mode" bound `EnableFFMPEGCustomCommand` (bool); when true → hides the normal per-type grid (`Visibility` via `ConversionSettingsToVisibility` group `ConversionSettingsToString→StringToValueType→BoolToVisibility`, parameter `EnableFFMPEGCustomCommand|System.Boolean|Visible;Collapsed` — BoolToVisibility param = `falseResult;trueResult`, `ValueConverters/Generic/BoolToVisibility.cs:22-41`) and shows `Custom Arguments` TextBox bound key `FFMPEGCustomCommand` (tooltip `FFMPEGCustomArgumentsTooltip`, help link → `https://ffmpeg.org/ffmpeg.html`); when false → normal grid visible.

Settings-key binding mechanics: values bind through `ConversionSettingsToString` (`ValueConverters/ConversionSettingsToString.cs`) with parameter `'Key[,DefaultValue]'` — `Convert` splits on **comma** (`:31-49`, 1 or 2 parts, anything else throws `The parameter format must be 'SettingsKey[,DefaultValue]'.`) and falls back to the default when the key is absent; `ConvertBack` (`:52-74`) takes the **whole parameter string as the key** (`:71`) and returns a `ConversionSettingsOverride(settingsKey, settingsValue)` struct — it does **not** split the comma, so a binding that passed `"Key,Default"` to `ConvertBack` would write under the literal key `Key,Default` and be silently dropped by the relevance filter. Every XAML binding therefore passes the bare key when two-way writes are expected. Only keys already **seeded** by `InitializeDefaultSettings` are writable (`ConversionPreset.SetSettingsValue` ignores irrelevant keys — `ConversionPreset.cs:327-352, 387-390`), which is exactly why `Ico`, `Pdf` and `Avif` presets show read-only-looking forms: nothing is writable that was never seeded.

Slider/control tables (verbatim from the XAML above; `ConversionSettingsEquals` parameters split on `'|'` as `Key | MatchValue`; writes go back as string):

| OutputType | Control | Settings key | Range / steps / ticks | Defaults (`InitializeDefaultSettings`, `ConversionPreset.cs:411-556`) | Notes |
|---|---|---|---|---|---|
| Wav | Radio group "Encoding": `8-bits/16-bits/24-bits/32-bits` (tooltips `Wav8/16/24/32bitsDescription`) | `AudioEncodingMode` ∈ `Wav8|Wav16|Wav24|Wav32` | 4 discrete | `Wav16` (force=true on re-init) | No bitrate slider for WAV — the EncodingQualitySlider is absent here; bit-depth is the only quality control (`ConversionPresetTemplates.xaml:58-84`) |
| Wav/Mp3/Ogg/Aac/Flac/(Avi/Mkv/Ogv/Webm audio section) | Radio "Channel count": Same than input file(0) / Mono(1) / Stereo(2) | `AudioChannelCount` | 0/1/2 | `0` | key seeded for Wav,Mp3,Ogg,Aac,Flac |
| Mp3 | VBR/CBR radios (tooltips `Mp3VbrDescription`/`Mp3CbrDescription`) | `AudioEncodingMode` ∈ `Mp3VBR|Mp3CBR` | — | `Mp3VBR` (force) | |
| Mp3 | `EncodingQualitySliderControl`, EncodingMode ← `AudioEncodingMode` | `AudioBitrate` | Mp3VBR: min 65 max 245, ticks `65 85 100 115 130 165 175 190 225 245`, recommended band 115–245; Mp3CBR: min 8 max 320, ticks `8 16 24 32 40 48 64 80 96 112 128 160 192 224 256 320`, band 128–256 | `190` (XAML TargetNullValue=190) | `Controls/EncodingQualitySliderControl.xaml.cs:77-174`; label `"{bitrate:0} kbit/s"` (`BitrateToString.cs:20`); caption `RecommendedBitrateRangeInBlue`; snap-to-ticks, coerce to nearest tick (`:186-201`) |
| Ogg | quality slider, EncodingMode fixed `OggVBR` | `AudioBitrate` | min 32 max 500, ticks `32 48 64 80 96 112 128 160 192 224 256 320 500`, band 80–192 | `160` (TargetNullValue) | |
| Aac | quality slider, EncodingMode fixed `AacVBR` | `AudioBitrate` | min 16 max 460, ticks `16 32 48 64 80 96 112 128 155 192 224 256 340 460`, band 96–256 | `128` | |
| Flac | (channel count only) | — | — | AudioChannelCount=0 | |
| Avi | video Quality slider | `VideoQuality` | 0–30, SmallChange 1, LargeChange 5, TickFrequency 1, band 20–28 | `20` | codec tag label "(Xvid)" |
| Mkv & Mp4 | video Quality (CRF) slider | `VideoQuality` | 0–51, Small 1 Large 6, band 20–33 | `28` | "(H.264)" |
| Mkv & Mp4 | Encoding speed ComboBox over `ConversionJob_FFMPEG.VideoEncodingSpeeds` = UltraFast,SuperFast,VeryFast,Faster,Fast,Medium,Slow,Slower,VerySlow (`ConversionJob_FFMPEG.cs:37-48`) | `VideoEncodingSpeed` | 9 options | `Medium` (`TargetNullValue=veryslow` in XAML is case-mismatched — real default comes from `InitializeDefaultSettings` "Medium") | labels via `VideoEncodingSpeed*Name` keys |
| Ogv | Quality | `VideoQuality` | 0–10, band 5–8 | `7` | "(theora)" |
| Webm | Quality | `VideoQuality` | 0–63, band 20–40 | `40` | "(vp9)" |
| Avi/Mkv/Ogv/Webm | EnableAudio checkbox + "(Mp3)/(AAC)/(vorbis)/(Ogg vorbis)" tag; audio quality slider | `EnableAudio` (bool), `AudioBitrate` | Avi: Mp3VBR ticks, default AudioBitrate `190`; Mkv: AacVBR, `128`; Ogv: OggVBR, `160` per defaults (TargetNullValue 128 in XAML); Webm: OggVBR, `160` (no TargetNullValue) | EnableAudio `True` | audio block disabled when checkbox off |
| Gif | FramesPerSecond slider | `VideoFramesPerSecond` | 1–30, Small 1 Large 4 TickFrequency 1, band 10–20 | `15` | |
| Videos (Avi/Mkv/Mp4/Ogv/Webm/Gif) | Scale slider + `{0:P0}` (Gif/Avi/Webm) or `{0:P1}` (Mkv/Ogv) label | `VideoScale` | 0.075–2.0, ticks `0.075 0.125 0.25 0.5 0.75 1 1.25 1.5 1.75 2`, SmallChange 0.075, snap-to-tick, **InvariantCulture binding** | `1` | |
| Videos | Rotation radios `None / 90° / 180° / 270°` (tooltips ZeroDegreesRotationTooltip "No rotation", NinetyDegreesRotationTooltip "90° counter clockwise rotation", OneEightyDegreesRotationTooltip "180° rotation", TwoSeventyDegreesRotationTooltip "90° clockwise rotation") | `VideoRotation` | values `0/90/180/270` | `0` | |
| Jpg & Webp | Quality slider | `ImageQuality` | 0–100, Small 5 Large 15 TickFrequency 5, band 30–100, TargetNullValue 25 (Webp default from XML: `40`, Jpg: `90`) | Jpg `90`, Webp `40` | |
| Jpg/Webp & Png | Scale slider + `{0:P1}` | `ImageScale` | 0.075–16, ticks `0.075 0.125 0.25 0.5 0.75 1 1.25 1.5 1.75 2 3 4 6 8 12 16`, snap, InvariantCulture | `1` | |
| Jpg/Webp & Png | Checkbox `ClampToLowestPowerOfTwoSize` | `ImageClampSizePowerOf2` | bool | `False` | |
| Jpg/Webp/Png/Avif | key `ImageMaximumSize` default `0` (no UI control in v2.2 templates — max-size editing exists only in the data model/doc 02) | `ImageMaximumSize` | — | `0` | verified: no XAML binds ImageMaximumSize; Avif has `ImageQuality=50`, `ImageScale=1`, `ImageRotation=0` defaults but **no data template** |
| Images (Jpg/Webp/Png) | Rotation radios (same 4 values) | `ImageRotation` | `0/90/180/270` | `0` | |
| All FFmpeg-typed audio/video | Advanced mode toggle + custom args | `EnableFFMPEGCustomCommand` (`False`), `FFMPEGCustomCommand` (`""`) | — | seeded for Aac,Flac,Ogg,Mp3,Wav,Avi,Mkv,Mp4,Ogv,Webm | keys absent for image/document types → toggle hidden (`ConversionSettingsRelevant` gate) |
| Ico, Pdf | nothing (EmptyDataTemplate) | Ico: none; Pdf: none | — | — | |

`InputPostConversionAction` + `OutputFileNameTemplate` apply to every preset (outside the per-type templates).

### 4.5 DiagnosticsWindow (log viewer)

- Layout: 60px header (LogIcon 48 + label `Diagnostics` "Logs"), `TabControl` bound `Path=(diagnostics:Debug.Data)` OneWay (`DiagnosticsWindow.xaml:37`); each tab header = `DiagnosticsData.Name`; content = read-only Consolas `TextBox` bound `Content` OneWay, no wrap, both scrollbars auto (`:43-51`).
- Update mechanics: `Debug.Data` is a static array recomputed from the thread-id dictionary; `Debug.StaticPropertyChanged` (invoked with property name "Data" when a new thread logs for the first time) drives tab creation (`Diagnostics/Debug.cs:55,142`). Message updates: `DiagnosticsData.Log` appends to an **unbounded `List<string>`** (there is **no ring buffer / no size cap** — the brief's "ring behavior" does not exist in v2.2), writes line + flush to the per-thread file, and raises `PropertyChanged(nameof(Content))`; `Content` rebuilds the full text on every getter call (`DiagnosticsData.cs:40-52,75-82`).
- **No copy/export buttons exist in v2.2** (verified full XAML/code-behind). The log files themselves are the export mechanism.
- File layout: folder `%LOCALAPPDATA%\FileConverter\Diagnostics-{H}h{M}m{S}s` (uniqueified via `PathHelpers.GenerateUniquePath` — `Debug.cs:40-44`); old `Diagnostics-*` folders older than 1 day are deleted on startup (`:26-38`); per-thread file `Diagnostics{managedThreadId}.log` (uniqueified) (`DiagnosticsData.cs:60-67`); first line = `DateTime.Now.ToLongDateString() + " " + ToLongTimeString()`; subsequent lines = the raw logged message **without per-line timestamps** (verbatim `diagnosticsData.Log(log)` in `Debug.cs:146`). Thread tab naming: first-created data is `"Application"`; later threads `"{Thread.Name} ({threadCount})"` (`Debug.cs:134-141`) — e.g. `ConversionQueueThread (1)`, `ConversionJob_FFMPEG (2)`, `CopyFilesToClipboardThread (n)`.
- `Debug.Release()` called from `Application.OnExit` closes writers ("Diagnostics manager released correctly.") (`Debug.cs:97-107`, `Application.xaml.cs:167`).
- `DiagnosticsViewModel` holds only `CloseCommand` (`ViewModels/DiagnosticsViewModel.cs:17-46`).

### 4.6 HelpWindow + Upgrade flow

HelpWindow content (`Views/HelpWindow.xaml:23-31`): three stacked paragraphs — `FileConverterStartHelp1` ("File Converter is a shell extension.", bold), `FileConverterStartHelp2`, `FileConverterStartHelp3` — the animated `FileConverterUsage.gif` (WpfAnimatedGif `gif:ImageBehavior.AnimatedSource`), and a single `Ok` button (`Resources.Ok`) firing `CloseCommand`. Onboarding premise: the app explains it is Explorer-integrated and shows nothing else.

`IUpgradeService` (`Services/IUpgradeService.cs:8-24`): event `NewVersionAvailable`; property `UpgradeVersionDescription`; methods `CheckForUpgrade()`, `DownloadChangeLog()`, `StartUpgrade()`, `CancelUpgrade()`.

`UpgradeService` (`Services/UpgradeService.cs`):
- Feed base URIs (`:20-24`): DEBUG build `https://raw.githubusercontent.com/Tichau/FileConverter/integration/`, RELEASE build `https://raw.githubusercontent.com/Tichau/FileConverter/master/`.
- Version manifest (`:160-198`): `GET {BaseURI} + "version.xml"` (or `+"version (x86).xml"` when compiled `BUILD32`); XML root `<Version>`, deserialized to `UpgradeVersionDescription` (`Services/UpgradeVersionDescription.cs`: `[XmlElement("Latest")] Version LatestVersion` with `Major/Minor/Patch` XML attributes; `[XmlElement("URL")] InstallerURL`; runtime-only props `ChangeLog`, `InstallerPath`, `InstallerDownloadInProgress`, `InstallerDownloadProgress`, computed `InstallerDownloadDone = !InProgress && Progress == 100`, `InstallerDownloadNotStarted = !InProgress && Progress == 0`, `NeedToUpgrade` — `:16-87`). Shipped manifests: `version.xml` = `<Latest Major="2" Minor="2" Patch="0"/>` URL `https://github.com/Tichau/FileConverter/releases/download/v2.2/FileConverter-2.2-x64-setup.msi`; `version (x86).xml` = `<Latest Major="1" Minor="2" Patch="3"/>` URL `https://github.com/Tichau/FileConverter/releases/download/v1.2.3/FileConverter-1.2.3-x86-setup.msi`.
- `CheckForUpgrade()` (`:48-94`): DEBUG always fetches; RELEASE reads file-Registry key `LastUpdateCheckDate` (`Registry.cs:202`; %LOCALAPPDATA%\FileConverter\Registry.xml — not HKCU), fetches only if `DateTime.Now - lastCheck > TimeSpan(1,0,0,0)` (1 day, `:56-64`); exceptions are swallowed into `Debug.Log("Failed to check upgrade: {msg}.")`; after success stores `DateTime.Now.ToFileTime()`; **compare: `if (versionDescription.LatestVersion <= Application.ApplicationVersion) return null;`** using the custom semantic `Version` operators (Major→Minor→Patch lexicographic, `Version.cs:75-90` — "2.2.0 <= 2.2.0" ⇒ no prompt); otherwise publishes description + raises `NewVersionAvailable`.
- App reaction: `UpgradeService_NewVersionAvailable` shows `Pages.Upgrade` and unsubscribes (`Application.xaml.cs:444-450`).
- `DownloadChangeLog()` (`:96-127`): sets ChangeLog = `Resources.DownloadingChangeLog`, fetches `{BaseURI}CHANGELOG.md`; failure ⇒ `Debug.LogError("Error while retrieving change log.")`, returns null.
- `StartUpgrade()` (`:129-146`): `NeedToUpgrade = true; await DownloadInstaller();` wrapped in catch that only `Debug.Log`s "Failed to download upgrade: {msg}." `DownloadInstaller()` (`:200-254`): refuses if a download is in progress (`throw new Exception("The installer download is currently in progress.")`); filename = last path segment of `InstallerURL` via regex `/([^/]*)` on the matches (default fallback `"FileConverter-setup.msi"`) (`:214-224`); target = `Path.GetTempPath() + fileName`; forces `ServicePointManager.SecurityProtocol = Tls12` (`:234`); WebClient `DownloadFileTaskAsync` with `DownloadProgressChanged → InstallerDownloadProgress = ProgressPercentage` (`:236,256-259`); on success sets progress 100, `InstallerDownloadInProgress = false`, **then `UpgradeVersionDescription = null`** (`:242-244`); on failure `Debug.LogError("Failed to download the new File Converter upgrade. You should try again or download it manually.")` + `NeedToUpgrade = false` (description retained) (`:246-251`).
- `CancelUpgrade()` (`:148-158`): logs "Cancel application upgrade.", sets `NeedToUpgrade = false`.
- `UpgradeViewModel` (`ViewModels/UpgradeViewModel.cs`): constructor immediately calls `DownloadChangeLog()` (`:28-32`); `DownloadInstallerCommand` → `StartUpgrade()` **then closes the Upgrade page** (`:73-79`); `LaunchInstallerCommand` → only closes the page (`:81-85`); `CloseCommand` → `navigationService.Close(Pages.Upgrade, args != null)`.
- UpgradeWindow UI (`Views/UpgradeWindow.xaml`): banner `UpgradeAvailable`; markdown changelog (ChangelogToMarkdown, no licence header); Row3 mutual-exclusive states driven by BoolToVisibility with parameter `"Collapsed"` (falseResult=Collapsed, trueResult defaults Visible): `InstallerDownloadNotStarted` → download/install button (DownloadIcon, `DownloadAndInstallButtonTitle` "Install when I exit File Converter", `DownloadAndInstallButtonDescription` "The update will be downloaded in background, and installed once you exit File Converter."); `InstallerDownloadInProgress` → "Upgrade download in progress..." + ProgressBar 0–100 (`InstallerDownloadProgress`), foreground MainDarkBrush; `InstallerDownloadDone` → install button (`InstallButtonTitle` "Install when I exit File Converter", `InstallButtonDescription` "The update has been downloaded. Exit File Converter and install the update now.", icon path literal `/FileConverter;component/Resources/ApplicationIcon.png` — **broken resource**: the shipped file is `ApplicationIcon.ico` (`UpgradeWindow.xaml:86` vs `FileConverter.csproj:325`), so that image silently fails).
- **Installer relaunch on exit** (`Application.xaml.cs:124-165` + `ApplicationTerminateArgs`): on `OnExit`, if `!isSessionEnding && UpgradeVersionDescription != null && NeedToUpgrade`: log "A new version of file converter has been found: {LatestVersion}."; empty `InstallerPath` → `Debug.LogError("Invalid installer path.")` (modal); else wait `while (InstallerDownloadInProgress) Thread.Sleep(1000)`; missing file → `Debug.LogError("Can't find upgrade installer ({path}). Try to restart the application.")`; else `ProcessStartInfo(installerPath) { UseShellExecute = true }` → `process.Start()` — MSI launched via shell (UAC elevation comes from the MSI itself); **no installer arguments are passed at all** (`startInfo.Arguments` never set; the log line `$"Start upgrade process: {fileName}{arguments}"` prints an empty argument tail); finally `Debug.Release()`.
- **Verified legacy defects in this chain (do NOT port blindly; see §7 ambiguities A1–A3)**: (1) successful download nulls `UpgradeVersionDescription` (`UpgradeService.cs:244`), so the exit-relaunch precondition `UpgradeVersionDescription != null` (`Application.xaml.cs:132`) fails — the "Install when I exit" promise silently no-ops unless the app exits **while** the download is still running; (2) if the download completes *during* the `OnExit` wait loop, the next condition read `upgradeService.UpgradeVersionDescription.InstallerDownloadInProgress` throws a NullReferenceException (`:143`); (3) closing the Upgrade window while download is pending cancels the upgrade entirely (`NavigationService.cs:112-116` + `UpgradeService.CancelUpgrade`).

### 4.7 Diagnostics data flow summary (who writes what)

`Debug.Log` → per-thread buffer + file (+ console if main thread). `Debug.LogError(string)` → modal MessageBox("Error") + stderr/console + file. `Debug.LogError(code, string)` → sets `FirstErrorCode` once + appends ` (code 0x{code:X})` + delegates to LogError(string) → therefore **every coded error also shows a modal dialog**. `Debug.Assert` → LogError on failure (no abort). Application exit code = first coded error (or 0).

---

## 5. LOCALIZATION & STRING CATALOG

### 5.1 Locale file inventory (`Application/FileConverter/Properties/`, exact)

29 `.resx` files (Phase 1.5 machine listing of `Application/FileConverter/Properties/`, cross-checked
against the `EmbeddedResource` items in `FileConverter.csproj:281-317`):

| # | File | Culture |
|---|---|---|
| 1 | `Resources.resx` | neutral (in-code English) — 161 keys |
| 2 | `Resources.ar-EG.resx` | ar-EG (Arabic Egypt) |
| 3 | `Resources.cs-CZ.resx` | cs-CZ |
| 4 | `Resources.de-DE.resx` | de-DE |
| 5 | `Resources.el-GR.resx` | el-GR |
| 6 | `Resources.en.resx` | en — **147** `<data>` elements (machine-recounted in Phase 1.5; an earlier draft said 151, which was the raw `"<data "` substring count that also matches the four example occurrences inside the resx schema comment) |
| 7 | `Resources.es-ES.resx` | es-ES |
| 8 | `Resources.fa-IR.resx` | fa-IR (Persian) |
| 9 | `Resources.fr-FR.resx` | fr-FR |
| 10 | `Resources.he-IL.resx` | he-IL (Hebrew) |
| 11 | `Resources.hi-IN.resx` | hi-IN |
| 12 | `Resources.hu-HU.resx` | hu-HU |
| 13 | `Resources.id-ID.resx` | id-ID |
| 14 | `Resources.it-IT.resx` | it-IT |
| 15 | `Resources.ja-jp.resx` | ja-jp (lowercase "jp" — non-canonical culture spelling) |
| 16 | `Resources.ko-KR.resx` | ko-KR |
| 17 | `Resources.pl-PL.resx` | pl-PL |
| 18 | `Resources.pt-BR.resx` | pt-BR |
| 19 | `Resources.pt-PT.resx` | pt-PT |
| 20 | `Resources.ru.resx` | ru |
| 21 | `Resources.ru-RU.resx` | ru-RU (both ru variants ship; ru-RU fuller — `Resources.ru.resx` leaves `DefaultPresetName` at its line 223 while `Resources.ru-RU.resx` has it at line 433, i.e. the neutral-`ru` file is the sparser of the two) |
| 22 | `Resources.sr-Cyrl.resx` | sr-Cyrl |
| 23 | `Resources.sr-Latn.resx` | sr-Latn |
| 24 | `Resources.sv-SE.resx` | sv-SE |
| 25 | `Resources.tr-TR.resx` | tr-TR |
| 26 | `Resources.vi-VN.resx` | vi-VN |
| 27 | `Resources.zh-CN.resx` | zh-CN |
| 28 | `Resources.zh-TW.resx` | zh-TW |
| 29 | `FileConverter.ur.resx` | Urdu — **mis-named**. The correct item name would be `Resources.ur.resx`; the csproj embeds this file as a plain `<EmbeddedResource Include="Properties\FileConverter.ur.resx" />` (`FileConverter.csproj:281`) with no `<Generator>`, `<ManifestResourceName>` or `<LastGenOutput>` metadata. Mechanism (from MSBuild's `AssignCulture` file-name rule `<name>.<culture>.resx`): the item *is* recognised as culture `ur`, but its manifest base name derives from the path and file stem, i.e. `FileConverter.Properties.FileConverter`, whereas `Properties/Resources.Designer.cs:42` constructs `new ResourceManager("FileConverter.Properties.Resources", typeof(Resources).Assembly)`. The generated `ur` satellite therefore carries a stream the `Properties.Resources` manager never asks for, and every Urdu lookup walks back to the neutral (English) set. Practical outcome, both ways round: **Urdu is unreachable** — either `Languages\ur` never appears in `Helpers.GetSupportedCultures` (`Helpers.cs:174-190`) so the language dropdown omits it, or the folder exists (post-build `robocopy` of `FileConverter.resources.dll`, `FileConverter.csproj:426-428`) and choosing Urdu still renders English. The CHANGELOG v2.2 line "New: Urdu translation (thanks to hamza­haroon1314)" (`CHANGELOG.md:8`) is non-functional in this snapshot. Phase 1.5 could not build the legacy solution (read-only boundary), so the two-branch statement above is the strongest claim the source supports. |

28 culture-specific resx files (rows 2–29) are present on disk. What the UI offers is a different
number: the language dropdown lists whatever `Helpers.GetSupportedCultures()` discovers at runtime —
every culture that has a `Languages\<culture>` folder next to the exe (`Helpers.cs:174-190`) — so
`ur` either never appears (no satellite emitted) or appears and still renders English (satellite
emitted under the manifest base name `FileConverter.Properties.FileConverter`, which the generated
`ResourceManager("FileConverter.Properties.Resources")` never asks for). Either branch means the
same user-visible fact: **no Urdu text in v2.2.0**. Also present: `Resources.en.Designer.cs`,
`Resources.Designer.cs` and `Settings.Designer.cs` (generated, excluded from the reference scan).

### 5.2 English string catalog — `Resources.resx`, all 161 keys, verbatim values

Resource base name `FileConverter.Properties.Resources` (`Resources.Designer.cs:42`). Values transcribed verbatim from `Properties/Resources.resx` (lines 120–618).

**Window/tab/section chrome**: `About` = "About" · `Application` = "Application" · `ConversionPresets` = "Conversion Presets" · `ConversionQueueTitle` = "Files to convert" · `Diagnostics` = "Logs" · `Settings` = "Settings" · `UpgradeWindowTitle` = "File Converter Updates" · `Preset` = "Preset" · `PresetFolder` = "Folder" · `NoPresetSelected` = "No preset selected".

**Buttons / context menu (ContextMenu items + dialogs)**: `AddNewPreset` = "New preset" · `CreateANewFolder` = "New folder" · `DuplicatePreset` = "Duplicate preset" · `ImportPresets` = "Import" · `ExportSelectedPresets` = "Export" · `RemoveSelectedPreset` = "Delete" · `MoveUpSelectedPreset` = "Move up selected preset" (unused by any v2.2 UI) · `MoveDownSelectedPreset` = "Move down selected preset" (unused) · `Save` = "Save" · `Ok` = "Ok" · `Close` = "Close" (unused in v2.2 UI) · `SeeChangeLog` = "See change log ..." · `DonateButtonTitle` = "Donate" · `DownloadAndInstallButtonTitle` = "Install when I exit File Converter" · `InstallButtonTitle` = "Install when I exit File Converter" · `CancelJobTooltip` = "Cancel" · `Help` = "help ?".

**Tooltips / descriptions**: `DiagnosticsButtonTooltip` = "Logs" · `SettingsButtonTooltip` = "Settings" · `ActionWhenConversionSucceedTitle` = "Action when conversion succeed" · `ActionWhenConversionSucceedDescription` = "Allow you to choose what you want to do with your input files if the conversion succeed" · `GitHubButtonDescription` = "Open GitHub project page" · `IssueButtonDescription` = "Report an issue" · `DocumentationButtonDescription` = "Open documentation" · `WebsiteButtonDescription` = "Open File Converter website" · `DonateDescription` = "Don't forget to reward my work if you like it :)" · `RecommendedBitrateRangeInBlue` = "Recommended bitrate range in blue" · `Mp3VbrDescription` = "Variable bitrate encoding" · `Mp3CbrDescription` = "Constant bitrate encoding" · `Wav8bitsDescription` = "PCM signed 8-bit little-endian" · `Wav16bitsDescription` = "PCM signed 16-bit little-endian" · `Wav24bitsDescription` = "PCM signed 24-bit little-endian" · `Wav32bitsDescription` = "PCM signed 32-bit little-endian" · `ChannelCountTitle` = "Channel count :" · `ChannelCountTooltip` = "Change the number of channels of the input file." · `MonoOption` = "Mono" · `StereoOption` = "Stereo" · `SameChannelCountOption` = "Same than input file" · `VideoEncodingQualityTooltip` = "Define the ratio 'file size' versus 'video quality'. A lower value will give you a smaller file, a greater value give you a better video quality." · `VideoEncodingSpeedTooltip` = "Define the ratio 'file size' versus 'compression duration'. A slow compression will give you a smaller file (for the same video quality) than a faster compression." · `ZeroDegreesRotationTitle` = "None" · `ZeroDegreesRotationTooltip` = "No rotation" · `NinetyDegreesRotationTitle` = "90°" · `NinetyDegreesRotationTooltip` = "90° counter clockwise rotation" · `OneEightyDegreesRotationTitle` = "180°" · `OneEightyDegreesRotationTooltip` = "180° rotation" · `TwoSeventyDegreesRotationTitle` = "270°" · `TwoSeventyDegreesRotationTooltip` = "90° clockwise rotation" · `AdvancedMode` = "Advanced mode" · `FFMPEGCustomArguments` = "Custom Arguments" · `FFMPEGCustomArgumentsTooltip` = "Custom FFMPEG command line arguments".

**Settings labels**: `AudioTitle` = "Audio" · `VideoTitle` = "Video" · `Encoding` = "Encoding :" · `EncodingSpeed` = "Encoding speed :" · `Quality` = "Quality :" · `Scale` = "Scale :" · `Rotate` = "Rotate :" · `FramesPerSecond` = "Frames per second :" · `ClampToLowestPowerOfTwoSize` = "Clamp to lowest power of 2 size" · `FileNameTemplate` = "File name template" · `InputExample` = "Input example" · `OutputExample` = "Output" · `OutputFormat` = "Output format" · `InputFormats` = "Input formats" · `PresetName` = "Preset Name" · `PresetFolderName` = "Folder Name" · `ConvertedFrom` = "Converted from" · `Language` = "Language" · `MaximumNumberOfSimultaneousConversions` = "Maximum number of simultaneous conversions" · `AutomaticallyExitWhenAllConversionsFinished` = "Automatically exit when all conversions finished" · `ExitWaitingDuration` = "Waiting duration before application exit" · `AutomaticallyCheckForUpdates` = "Automatically check for updates when File Converter starts" · `CopyFilesInClipboardAfterConversion` = "Copy files in clipboard after conversion" · `HardwareAccelerationMode` = "Hardware acceleration mode" · `DefaultPresetName` = "New preset" · `DefaultFolderName` = "New folder" · `ConversionArchives` = "Conversion Archives" · `OutputFileNameTemplateSample` = "C:\Music\Artist\Album\Song.wav".

**Enum display names (`ObjectToLocalizedString` convention `{TypeName}{Value}Name`)**: `InputPostConversionActionNoneName` = "None" · `InputPostConversionActionMoveInArchiveFolderName` = "Move in an archive folder" · `InputPostConversionActionDeleteName` = "Delete" · `VideoEncodingSpeedUltraFastName` = "Ultra Fast" · `VideoEncodingSpeedSuperFastName` = "Super Fast" · `VideoEncodingSpeedVeryFastName` = "Very Fast" · `VideoEncodingSpeedFasterName` = "Faster" · `VideoEncodingSpeedFastName` = "Fast" · `VideoEncodingSpeedMediumName` = "Medium" · `VideoEncodingSpeedSlowName` = "Slow" · `VideoEncodingSpeedSlowerName` = "Slower" · `VideoEncodingSpeedVerySlowName` = "Very Slow" · `StringAudioName` = "Audio" · `StringVideoName` = "Video" · `StringImageName` = "Image" · `StringAnimatedImageName` = "Animated Image" · `StringDocumentName` = "Document" · `StringMiscName` = "Misc" · `HardwareAccelerationModeOffName` = "Off" · `HardwareAccelerationModeCUDAName` = "CUDA (Nvidia)" · `HardwareAccelerationModeAMFName` = "Advanced Media Framework (AMD)" · `HardwareAccelerationModeD3D11Name` = "Direct3D 11" (no enum member — dead key) · `HardwareAccelerationModeDXVA2Name` = "Direct3D 9/DXVA2" (dead) · `HardwareAccelerationModeOpenCLName` = "OpenCL" (dead) · `HardwareAccelerationModeVulkanName` = "Vulkan" (dead).

**Conversion state labels (`UserState`)**: `ConversionStatePrepareConversion` = "Prepare conversion" · `ConversionStateInQueue` = "In queue" · `ConversionStateReadIntputImage` = "Read input image" · `ConversionStateReadDocument` = "Read document" · `ConversionStateConversion` = "Conversion" · `ConversionStateExtraction` = "Extraction" · `ConversionStateDone` = "Done" · `ConversionStateFailed` = "Failed". (No `ConversionStateUnknown`/`Ready` UI strings exist; the `Unknown`/`Ready` states never set a userState string of their own beyond the constructor's "Prepare conversion"/queue transitions.)

**Auto-exit messages**: `ApplicationWillTerminateInMultipleSeconds` = "The application will automatically terminate in {0} seconds." · `ApplicationWillTerminateInOneSecond` = "The application will automatically terminate in 1 second." · `ApplicationIsTerminating` = "The application is terminating.".

**Upgrade window**: `UpgradeAvailable` = "An update for File Converter is available. It is strongly recommended that you install it as soon as possible!" · `DownloadAndInstallButtonDescription` = "The update will be downloaded in background, and installed once you exit File Converter." · `InstallButtonDescription` = "The update has been downloaded. Exit File Converter and install the update now." · `UpgradeDownloadInProgress` = "Upgrade download in progress..." · `DownloadingChangeLog` = "###Downloading change log ...".

**Help window**: `FileConverterStartHelp1` = "File Converter is a shell extension." · `FileConverterStartHelp2` = "That means it is integrated into the Windows explorer." · `FileConverterStartHelp3` = "To use File Converter please open the explorer and right-click on any file you like to bring up the context menu where you will find File Converter commands (see the readme file to see the list of compatible file formats).".

**Licence headers (About page prelude, `ChangelogConverter`)**: `LicenceHeader1` = "**This program is free software**." · `LicenceHeader2` = "You can redistribute it and/or modify it under the terms of the GNU General Public License." · `LicenceHeader3` = "This program is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY. See the GNU General Public License (available in the installation folder: `documentation/licensing/LICENSE.md`) for more details.".

**Errors (`Error*` family — job-level failure strings)**: `Error` = "Error" (MessageBox caption) · `ErrorCanceled` = "Canceled." · `ErrorCantFindFFMPEG` = "Fail to find ffmpeg executable. You should try to reinstall the application." · `ErrorCDAExtractionFailed` = "Audio CD track extraction failed." · `ErrorCDDriveNotReady` = "CD drive is not ready." · `ErrorFailedToLaunchFFMPEG` = "Fail to launch ffmpeg." · `ErrorFailToCreateOutputPathFolders` = "Fail to create output path folders." · `ErrorFailToGenerateUniqueOutputPath` = "Fail to generate a unique output file path." · `ErrorFailToReadCDDrive` = "Fail to read cd drive '{0}'." · `ErrorFailToRetrieveInputPathDriveLetter` = "Fail to retrieve input path drive letter." · `ErrorFailToRetrieveTrackNumber` = "Fail to retrieve track number from the cda input path." · `ErrorFailToUseCDDriveOpen` = "Fail to use the CD drive because it is opened." · `ErrorInputTypeIncompatibleWithOutputType` = "The input file type is not compatible with the selected output file type." · `ErrorInvalidOutputPath` = "Invalid output path generated by output file path template." · `ErrorUnsupportedOutputFormat` = "Unsupported output format '{0}'." · `ErrorCantFindOutputFiles` = "Can't find the output file(s)." · `ErrorConversionFailedWithOutput` = "The conversion job failed but there is an output file that does exists." · `ErrorDuringJobInitialization` = "Error during conversion job initialization." · `ErrorCantLoadSettings` = "Can't load file converter user settings. Do you want to fall back to default settings ?" (Yes/No dialog — Yes deletes `Settings.user.xml` and re-loads, No ⇒ `Settings == null` ⇒ exit code 0x04; `SettingsService.cs:134-150`) · `ErrorMicrosoftOfficeIsNotAvailable` = "Microsoft Office must be installed in order to convert Office documents." · `ErrorUnableToUseMicrosoftOffice` = "Fail to open document with Microsoft Office (check if your licence/installation is valid)." · `ErrorMicrosoftExcelIsNotAvailable` = "Microsoft Excel must be installed in order to convert Excel documents." · `ErrorMicrosoftPowerPointIsNotAvailable` = "Microsoft PowerPoint must be installed in order to convert PowerPoint documents." · `ErrorMicrosoftWordIsNotAvailable` = "Microsoft Word must be installed in order to convert Word documents.".

**Multi-line help**: `OutputFilePathTemplateHelp` =
```
(p): input file path
(f): input filename
(o): output extension type
(i): input extension type
(d0): input parent folder
(d1): input sub parent folder
...
(n:i): page number index
(n:c): total page count

Special paths:
(p:d): my documents path
(p:m): my music path
(p:v): my videos path
(p:p): my pictures path

use maj for uppercase version
```
(verbatim, including the literal "..." line in the original string — `Resources.resx:264-282`).

Key-count audit (Phase 1.5, machine-recomputed): `Properties/Resources.resx` contains **161** `<data>`
elements (first key `About` at line 120, last key `HardwareAccelerationModeVulkanName` at line 616;
`xml.etree` element count = 161 — the raw substring count `165` also matches the four examples inside
the resx schema comment, which is why the naive count differs). Every one of the 161 keys appears in
this § 5.2 catalog and every quoted value was diffed against the resx: **0 mismatches**
(`OutputFilePathTemplateHelp` is quoted as a fenced block, § 5.2 last item).

Referencing analysis (regex scan for `Resources.<Key>` across every `.cs`/`.xaml` under
`FileConverter/Application/`, generated `*.Designer.cs` excluded):

* **18 keys are only reachable dynamically** — `ObjectToLocalizedString`
  (`ValueConverters/Generic/ObjectToLocalizedString.cs:18-30`) builds the key as
  `"{TypeName}{Value}Name"` with spaces stripped, so `StringAudioName`, `StringVideoName`,
  `StringImageName`, `StringAnimatedImageName`, `StringDocumentName`, `StringMiscName`,
  the nine `VideoEncodingSpeed*Name` and the three `InputPostConversionAction*Name` are used at
  runtime even though no literal reference exists. They are **not** orphans and must ship.
* **4 keys are genuinely dead** — `HardwareAccelerationModeD3D11Name`,
  `HardwareAccelerationModeDXVA2Name`, `HardwareAccelerationModeOpenCLName`,
  `HardwareAccelerationModeVulkanName`: `Helpers.HardwareAccelerationMode` has only
  `Off|CUDA|AMF` (`Helpers.cs:355-360`) and `HardwareAccelerationModeToString`
  (`ValueConverters/HardwareAccelerationModeToString.cs:13-21`) maps exactly those three, so nothing
  can ever ask for the other four.
* **3 UI keys are unreferenced** — `Close`, `MoveUpSelectedPreset`, `MoveDownSelectedPreset`
  (no v2.2 command or XAML binds them).
* **`ErrorMicrosoftOfficeIsNotAvailable` is NOT an orphan** — it is the `default:` arm of
  `ConversionJob_Office.Initialize` (`ConversionJobs/ConversionJob_Office.cs:52`), reached whenever
  `ApplicationName.None` (or any future member) is probed; an earlier draft of this document claimed
  it was referenced nowhere and that was wrong. Total orphan/dead set for the Go catalog to prune =
  **7 keys** (4 dead + 3 unused UI), not 8.

Hardcoded strings outside the resx remain as listed in the paragraph below (§ 5.2 last item).

**Strings NOT in Resources.resx (hardcoded — must be carried verbatim in the Go catalog if parity demanded)**: shell menu "File Converter" / "Configure presets..." (`FileConverterExtension.cs:103,176`); extension MessageBoxes §1.7/1.8; CLI exit-code messages ("Invalid format." ×4, "Failed to register shell extension {path}.", "Failed to unregister shell extension {path}.", "Failed to execute post install initialization.", "Can't read input files list: {exception}", "Invalid conversion preset '{name}'.", "Unknown application argument '--{parameterTitle}'.", the full 0x04 settings text from §2.3, "Invalid installer path.", "Can't find upgrade installer ({installerPath}). Try to restart the application.", "Fail to execute conversion job.", "Failure during conversion: {exception}"), `Application.xaml.cs` §2.3; Debug console/banner "File Converter v2.2 (64 bits)"; preset-name/template validation sentences (`PresetNode.cs:81-225` — 9 strings, incl. per-character dynamic quotes); Settings import/export dialog titles + filter "Preset file (*.xml)|*.xml" (`SettingsViewModel.cs:597-598, 654-655`); "Design Mode" (`ConversionJob.cs:28`); copyright line (`SettingsWindow.xaml:490`); "Can move element in target." (`SettingsWindow.xaml.cs:274`); the `ConversionJob_FFMPEG` pass names "Conversion"/"Indexing colors"; FFmpeg child-process log lines (doc 01).

### 5.3 Runtime language mechanism

- `Helpers.GetSupportedCultures()` (`Helpers.cs:174-190`): enumerate `CultureInfo.GetCultures(CultureTypes.AllCultures)`, yield only those with non-empty `Name` for which `Directory.Exists(exeLocation + "Languages\" + culture.Name)` where `exeLocation = Path.GetDirectoryName(Uri.UnescapeDataString(new UriBuilder(Assembly.GetExecutingAssembly().CodeBase).Path))`. Satellite DLL layout comes from the post-build robocopy step (§2.9).
- Language persistence: `Settings.ApplicationLanguageName` XML element (`Settings.cs:94-117`); `ApplicationLanguage` CultureInfo property setter applies `Thread.CurrentThread.CurrentCulture/CurrentUICulture` **immediately on the UI thread** (`:76-91`).
- Auto-detection on first run (`OnDeserializationComplete`, `Settings.cs:240-276`): clamp `DurationBetweenEndOfConversionsAndApplicationExit` into `[0, 10]`; per-preset deserialization hooks; if no stored language: walk `GetSupportedCultures()` looking for an exact match of `CurrentUICulture` (break) else a match of `.Parent`; none → log "Can't find supported culture info for culture {ci}. Fallback to default culture." and use `CultureInfo.GetCultureInfo("en")`.
- Worker threads inherit the language via `Helpers.InstantiateThread` (`Helpers.cs:234-266` §3.2) — notably so `ObjectToLocalizedString`/job `UserState` lookups inside threads resolve in the right culture.
- Changing the language in Settings takes effect for newly-created threads and future `Properties.Resources` lookups on the UI thread immediately after restart semantics of satellite culture switching; legacy does not rebuild windows.
- "Conversion Archives" localized folder name: key `ConversionArchives` (`Resources.resx:439-441`) → `ConversionPreset.ConversionArchiveFolderName` (`ConversionPreset.cs:238-245`) → `ConversionJob.OnConversionSucceed` move target `dirname(input) + "\\" + name` (`ConversionJob.cs:428-440`).

### 5.4 RTL handling — verified finding

There is **no RTL-specific code in the entire legacy application**: no `FlowDirection`, no `RightToLeft` usage anywhere in `Application/` (the only `RightToLeft` hit is `RegexOptions.RightToLeft` in `PathHelpers.cs:17` — an unrelated filename regex). WPF controls therefore render LTR layout even for `ar-EG`, `he-IL`, `fa-IR`, `ur` strings (text shaping/mirroring happens per-run by the text stack only). The Go port inherits this: translate strings, keep LTR chrome, unless the product owner explicitly wants RTL (blueprint §6.7).

---

## 6. GO / WAILS MODERNIZATION CONTRACT — **BLUEPRINT** (derived requirements, NOT legacy behavior)

Everything in this section is prescriptive for `file-converter-go`; it is derived from the contract above and from `documentation/development/AGENTS.md` §3 rules.

### 6.1 Single instance + multi-launch coalescing

- Wails v2 `options.SingleInstanceLock{ UniqueId: "FileConverterGo-AF9B72B5-F4E4-44B0-A3D9-B55B748EFE90", OnSecondInstanceLaunch: app.onSecondInstanceLaunch }` (unique id embeds the legacy COM GUID; matches `documentation/development/CRUSH.md` §1 Failure Mode 3 idiom exactly).
- Problem solved: Explorer launches one process **per context-menu click**, and Windows 10/11 Explorer can split huge selections into several `ConvertFiles` launches (plus double-clicks, repeated menus). Legacy has no coalescing (§2.9 first bullet) → one window + one queue per launch, N windows for N selections.
- Required: second-instance argv (`--conversion-preset`, `--input-files <tmpfile>`, positional paths) forwarded over the Wails IPC and **appended to the single running queue** (re-open/raise Main window), with a batch window of ~150–300 ms to merge bursts before starting the queue drain; temp file cleanup still owned by the launching (short-lived) Explorer child — the primary process must read then delete after ingestion (differs from legacy delete-on-exit; document in code).
- Transport named pipe `\\.\pipe\FileConverterGoIPC` is available for auxiliary control messages per project rules; argv forwarding must work even when the pipe is busy — the Wails second-instance channel is the normative path, the pipe is supplementary (health/query), never the only route.

### 6.2 Required CLI parity surface

Implement byte-compatible flags: `--post-install-init`, `--register-shell-extension <path>`, `--unregister-shell-extension <path>`, `--version` (prints `2.2.0` **or** the Go release's own version to stdout via parent-console attach, then exits), `--settings`, `--conversion-preset "<FullName>"`, `--input-files "<txtPath>"`, `--verbose`, bare positional paths, zero-arg help window. Keep the empty-arg skip, `strings.ToLowerInvariant` on flag titles, and the 8,000-char temp-list producer/consumer pair (§1.8/§2.2) so old scripted invocations keep working. Unknown flags should exit nonzero instead of the legacy silent no-exit path.

### 6.3 Child process rules

Every spawned process (`ffmpeg.exe`, `gswin64c.exe`, reg helpers): `SysProcAttr{ HideWindow: true, CreationFlags: 0x08000000 }` (CREATE_NO_WINDOW) — never a console flash for 500 jobs; stream stdout/err via real pipes (`-n -progress pipe:1`, stderr parsing per doc 01); put children in a Windows Job Object with KILL_ON_JOB_CLOSE so app termination never orphans encoders; propagate cancel by killing the `context`-bound process when `CancelRequested` (parity with `ConversionJob_FFMPEG.cs:453-456`).

**There is no `magick.exe` in the legacy product and none on this machine.** ImageMagick ran in-process through the `Magick.NET-Q16-AnyCPU` NuGet (`FileConverter.csproj:395-397`), so a CLI-ffmpeg-only + pure-Go image pipeline is the locked Go design — see `documentation/specifications/00_MASTER_BLUEPRINT_GO_WAILS.md` § 7 for the full decision, the measured bundled-ffmpeg capability matrix, and the ICO/PDF/AVIF encoders this replaces.

### 6.4 Taskbar progress + clipboard

- Taskbar: ITaskbarList4 `SetProgressValue(hwnd, done, total)` (or Wails extension call) fed with the legacy aggregation — value = mean(jobProgress), state = Failed→error / InProgress→normal / else none (§4.2).
- Clipboard: copy output file list as `CF_HDROP` (a plain text-clipboard library is insufficient — use `golang.org/x/sys/windows` `OpenClipboard`/`SetClipboardData` with a `DROPFILES` struct payload) equivalent to `Clipboard.SetFileDropList` (§3.2 step 4). Preserve the STA-host-thread discipline.

### 6.5 Event throttling for IPC

FFmpeg can emit `out_time` lines many times per second × 500 jobs. Contract: Go aggregates per-job progress into a 100 ms flush timer, coalesces per job id, emits ONE `runtime.EventsEmit(ctx, "queue:update", snapshot)` per flush (§4.2 UI only needs ~10 Hz). User activity (pointer-down, wheel, key on the queue window) resets the auto-exit countdown (§2.8 — new behavior; legacy cancels only by opening Settings/Diagnostics/Upgrade).

### 6.6 Virtualized list requirement

Main queue renders 500–5,000 rows at 60 fps: `@tanstack/react-virtual` windowed list (legacy ItemsControl is non-virtual — §4.2). Row contract = §4.2 anatomy (state color table §4.2, ETA formula, `UserState` strings, cancel/success/fail icon visibility rules incl. Office disabled-cancel state).

### 6.7 Localization system

Ship one JSON catalog per culture code of §5.1 (canonicalize `ja-jp`→`ja-JP`, fold `ru`/`ru-RU`), keys = §5.2 table verbatim; include `ConversionArchives` (localized archive folder name), `String*Name` category keys, `VideoEncodingSpeed*Name`, `InputPostConversionAction*Name`, `HardwareAccelerationMode{Off,CUDA,AMF}Name`; drop the **7** orphan/dead keys identified in the §5.2 key-count audit (`Close`, `MoveUpSelectedPreset`, `MoveDownSelectedPreset`, `HardwareAccelerationModeD3D11Name`, `HardwareAccelerationModeDXVA2Name`, `HardwareAccelerationModeOpenCLName`, `HardwareAccelerationModeVulkanName`) — 161 − 7 = **154 keys per catalog**. The 18 dynamically-resolved `*Name` keys must be kept: §5.2's audit lists them explicitly and `internal/domain` reproduces the `"{TypeName}{Value}Name"` (spaces stripped) lookup convention in one place (`frontend/src/i18n/translate.ts`). No RTL mirroring in v1 (parity with §5.4); reserve a `direction: rtl` flag per catalog for a future opt-in.

---

## 7. AMBIGUITIES / LEGACY DEFECTS FLAGGED FOR THE AUDITOR

A1. **Upgrade install-on-exit is effectively broken in v2.2.0**: successful download nulls the service description (`UpgradeService.cs:244`) while `OnExit` requires it non-null (`Application.xaml.cs:132`) and re-reads it inside the wait loop (`:143` → NRE race). The installer launch (`:158-163`) also passes **no command-line arguments** despite the task brief expecting "installer relaunch on exit with args" — there are none in the source.
A2. **`--register-shell-extension`/`--unregister-shell-extension` with a missing value `break`s instead of exiting** (`Application.xaml.cs:278-279, 298-299`) — parsing continues and the error code 0x0B/0x0D is still recorded; the process then falls through to `RunConversions` with a possibly empty preset name (no-op) — exit code preserved, no explicit shutdown.
A3. **`ErrorMicrosoftOfficeIsNotAvailable` IS reachable** — correction to the Phase-1 draft, which called it an orphan. It is the `default:` arm of the per-application switch in `ConversionJob_Office.Initialize` (`Application/FileConverter/ConversionJobs/ConversionJob_Office.cs:51-53`), reached when `Application` is `ApplicationName.None`. Since every concrete job (Word/Excel/PowerPoint) overrides `Application` with a real value, the arm is unreachable *through the factory today*, but it is not dead code: any future Office job type or a `None` application hits it. It must stay in the Go string catalog. The genuine orphan set is only `Close`, `MoveUpSelectedPreset`, `MoveDownSelectedPreset` + the 4 `HardwareAccelerationMode{D3D11,DXVA2,OpenCL,Vulkan}Name` keys (7 total — see § 5.2 audit).
A4. **`FileConverter.ur.resx` naming** (`FileConverter.csproj:281`) breaks the neutral-resource pairing:
    the generated satellite (if any) carries manifest base `FileConverter.Properties.FileConverter`
    while `Resources.Designer.cs:42` asks for `FileConverter.Properties.Resources`, so Urdu strings can
    never be returned. The file itself is a complete translation (**161 `<data>` elements — the same
    key count as the neutral resx**), so nothing is lost by the port: `frontend/src/i18n/ur.json` is
    generated straight from it and Urdu becomes *more* functional than it ever was in C#. Whether
    `Languages\ur` exists at runtime (i.e. whether Urdu appears in the legacy dropdown at all) can only
    be settled by building the legacy solution, which the read-only boundary forbids; the audit records
    both branches in § 5.1 row 29 rather than guessing.
A5. **`Resources.ru.resx` vs `Resources.ru-RU.resx` overlap**: `ru` file is sparser (its `DefaultPresetName` at line 223 vs 433 in `ru-RU`) — .NET will prefer `ru-RU` for that culture and `ru` for neutral Russian; port can fold to `ru`.
A6. **Brief vs source corrections**: DiagnosticsWindow has **no** copy/export buttons (§4.5); `DiagnosticsData` has **no** ring buffer (§4.5); `IConversionService` has **no** CancelAll (§3.1); default/external presets have **no** delete/rename restrictions (§4.3); `CancelAutoExit` is **not** wired to mouse input (§2.8); the "Preparing" UI wording is actually the string "Prepare conversion" (§4.2); per-type `EncodingQualitySliderControl` has no CRF/WAV modes (CRF-like `VideoQuality` sliders are plain XAML sliders; WAV uses 4 bit-depth radios) (§4.4); Avif has data-model defaults but **no settings UI template**; `Mp4` reuses the Mkv template; `Webp` reuses the Jpg template (§4.4).
A7. **MaximumNumberOfSimultaneousConversions slider** (1–16, §4.3 tab 2) writes an int into settings; queue clamps `<=0` to `max(1, CPU/2)` at service construction only (§3.2) — changes require app restart in legacy (service reads it once in ctor).
A8. **Installer `Languages` feature** references ComponentGroup `Languages` not defined inside `Installer/Product.wxs` — it is produced by the WiX project automation (likely `Installer.wixproj` harvest, not readable here); Go port packaging must enumerate the `Languages\*` directories itself.

**End of document.**
