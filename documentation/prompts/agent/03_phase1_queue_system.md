# 03 — Phase 1 analyst 3/3: queue, shell & system contract

- Agent name: `alexander-tomas-doc3-queue-contract` (write scope, 222 tool calls)
- Produced: `documentation/specifications/03_QUEUE_AND_SYSTEM_CONTRACT.md` (final 818 lines after audit)

```text
You are AGENT 3 of a Phase-1 reverse-engineering swarm porting the legacy C# app
"File Converter" v2.2.0 to Go+Wails+React. Your job: read legacy source EXHAUSTIVELY and
write ONE specification document covering the SYSTEM CONTRACT: shell extension, CLI
protocol, process/queue lifecycle, window/UI behavior, diagnostics, upgrade, localization.

WORKSPACE: C:/Users/akega/OneDrive/เดสก์ท็อป/code/gap-img
- Legacy code (STRICTLY READ-ONLY — never write/edit/build anything there): FileConverter/
- Your output file (the ONLY file you create):
  file-converter-go/docs/03_QUEUE_AND_SYSTEM_CONTRACT.md

TOOLING NOTES: Use the Read/Write/Grep/Glob tools (they handle the Unicode path). The bash
shell is mvdan/sh WITHOUT grep/sed/head; avoid shell text pipelines. If you must use bash,
quote paths and never modify FileConverter/.

ZERO-LAZINESS MANDATE (violations = failed build, rewrite required):
- No `TODO`, `FIXME`, `TBD`, `etc.`, `...` placeholders, "similar to above",
  "omitted for brevity" anywhere in your document.
- Every flag, error code, event, formula, string key extracted VERBATIM with `file:line`
  references (paths relative to FileConverter/) so a Go engineer never has to read the C#
  again.
- Completeness over brevity.

READ IN FULL:
- FileConverter/Application/FileConverterExtension/FileConverterExtension.cs (all ~400
  lines), ConversionPresetReference.cs, app.manifest, Properties/AssemblyInfo.cs
- FileConverter/Application/FileConverter/Application.xaml.cs, Application.xaml,
  ApplicationTerminateArgs.cs, Pages.cs, Helpers.cs
- FileConverter/Application/FileConverter/Services/ConversionService.cs (contract view),
  NavigationService.cs, INavigationService.cs, UpgradeService.cs,
  UpgradeVersionDescription.cs, IUpgradeService.cs
- FileConverter/Application/FileConverter/Diagnostics/Debug.cs, DiagnosticsData.cs
- FileConverter/Application/FileConverter/ViewModels/*.cs (MainViewModel, SettingsViewModel,
  PresetNode, InputExtension, InputExtensionCategory, OutputTypeViewModel,
  DiagnosticsViewModel, HelpViewModel, UpgradeViewModel, ViewModelLocator)
- FileConverter/Application/FileConverter/Views/MainWindow.xaml(.cs),
  SettingsWindow.xaml(.cs), DiagnosticsWindow.xaml(.cs), HelpWindow.xaml(.cs),
  UpgradeWindow.xaml(.cs), BindableSelectedItemBehavior.cs, DragDropExtension.cs
- FileConverter/Application/FileConverter/Controls/ConversionJobControl.xaml(.cs),
  EncodingQualitySliderControl.xaml(.cs), IconButton.cs
- FileConverter/Application/FileConverter/ValueConverters/*.cs including Generic/
  (esp. ConversionJobToEstimatedRemainingDuration, ConversionJobsToProgressValue,
  ConversionJobsToProgressState, ConversionStateToBrush, BitrateToString,
  HardwareAccelerationModeToString, ConversionSettingsRelevant, ConversionSettingsToString)
- FileConverter/Application/FileConverter/Views/Resources/Colors.xaml (hex palette only skim)
- FileConverter/Application/FileConverter/Properties/Resources.resx (key catalog + English
  values for UI/error strings) and the full list of Resources.*.resx locale files
- FileConverter/Installer/Product.wxs, DebugInstaller.bat
- FileConverter/CHANGELOG.md (only the 2.2 section, for behavioral context),
  FileConverter/version.xml
Cross-reference but do NOT re-document: conversion math (doc 01) and XML/template data
model (doc 02) live in sibling files — link to them by name.

WRITE file-converter-go/docs/03_QUEUE_AND_SYSTEM_CONTRACT.md with these sections:

1. WINDOWS SHELL EXTENSION (COM) CONTRACT
   - Class/registration: ComVisible GUID {AF9B72B5-F4E4-44B0-A3D9-B55B748EFE90}, SharpShell
     SharpContextMenu, COMServerAssociation AllFiles, strong-name (.snk), Register64/
     Unregister64 via Helpers.RegisterShellExtension (admin requirement, RegAsm output,
     error codes 0x0B/0x0C/0x0D/0x0E).
   - CanShowMenu(): extension cache + "any preset matches any extension" rule.
   - CreateMenu() full anatomy: root "File Converter" item + icon, RefreshPresetList()
     including the MULTI-FILE INTERSECTION ENABLE RULE (menuEntry.Enabled =
     ExtensionRefCount == extensionCache.Count — enabled only if preset supports EVERY
     distinct selected extension), folder submenu tree from '/'-delimited FullName,
     zero-width space \u200B uniquification, DisplayPresetIcons registry toggle,
     separators, "Configure presets..." item (invokes exe with --settings), preset icon
     fallback logic.
   - Execute path: how a clicked preset launches the exe; the 8,000-char
     MaximumProcessArgumentsLength branch (direct args vs temp file), exact temp file
     naming %TEMP%\file-converter-input-list[-N].txt with uniqueness loop, UTF-8
     line-per-path content, --input-files handoff, deletion AFTER process exit (file-list
     cleanup code path), process error handling.
   - Windows 11 note: document observed mechanics (classic verb menu) without inventing
     features.

2. CLI PROTOCOL & PROCESS CONTRACT
   - Every flag parsed in Application.xaml.cs: --post-install-init,
     --register-shell-extension <path>, --unregister-shell-extension <path>, --version
     (prints to stdout via AttachConsole(ATTACH_PARENT_PROCESS) then exits), --settings,
     --conversion-preset <name>, --input-files <txtPath>, --verbose, bare positional file
     paths, zero-arg help launch. Exact parse loop semantics (ToLowerInvariant, empty-arg
     skip, index advance, unknown-flag behavior).
   - Full error-code table: every Debug.LogError(errorCode: 0xNN...) literal in
     Application.xaml.cs + SettingsService/Helpers with meaning, trigger condition, and
     shutdown behavior; exit-code semantics: Application.AskForShutdown ->
     Application.Shutdown(Debug.FirstErrorCode); auto-exit timer details
     (DurationBetweenEndOfConversionsAndApplicationExit countdown loop, Thread.Sleep(1000),
     remainingTime--).
   - Startup order: RegisterServices DI list (every interface->impl registration), settings
     load, upgrade check trigger conditions, RunConversions flow (preset lookup by name,
     job creation per file, RegisterConversionJob, needToRunConversionThread),
     ConversionService_ConversionJobsTerminated -> auto exit vs clipboard, session-ending
     flag.

3. QUEUE / CONCURRENCY SYSTEM CONTRACT (interface level)
   - IConversionService surface: methods, events (ConversionJobsTerminated payload),
     ObservableCollection of jobs consumed by MainViewModel; RegisterConversionJob
     while-running semantics; CancelAll/cancel command rules (which states allow cancel);
     thread naming via Helpers.InstantiateThread.
   - Cross-reference doc 01 for pool math, cite the contract the UI depends on (progress
     0..1, state enum, userState strings).

4. WINDOW/NAVIGATION/MVVM STATE SPEC
   - NavigationService: RegisterPage flags (modal/singleton), Pages constants, which flags
     show which windows (showHelp/showSettings/verbose/needToRunConversionThread matrix
     from OnStartup), window dimensions/styles from XAML, close behaviors.
   - MainWindow + ConversionJobControl: job row anatomy (icon, preset name, filename
     ellipsis strategy, progress bar, speed/ETA, cancel button), ConversionStateToBrush
     color table (Unknown/Ready/InProgress/Done/Failed exact hex), ETA formula from
     ConversionJobToEstimatedRemainingDuration VERBATIM (progress==0 guards, elapsed math,
     "Preparing..." states), taskbar progress: ConversionJobsToProgressValue/State exact
     aggregation, auto-exit countdown UI text (Properties.Resources keys +
     DurationBetweenEndOfConversionsAndApplicationExit 0-10s slider), every user event
     calling CancelAutoExit (mouse click/wheel? enumerate from MainWindow.xaml.cs +
     Application.xaml.cs).
   - SettingsWindow + PresetNode tree: add/rename/move/duplicate/delete preset+folder rules
     (exact allowed ops + restrictions for external/default presets), drag-and-drop
     re-parenting rules from DragDropExtension.cs, import/export XML menu wiring, right
     pane inspector: InputExtension category tri-state logic, OutputTypeViewModel selection
     filtering presets when output incompatible (exact behavior), dynamic settings
     visibility matrix via ConversionSettingsRelevant + ConversionSettingsToString +
     EncodingQualitySliderControl (min/max/step/ticks/unit per encoding mode: VBR vs CBR vs
     WAV bit-depth vs CRF, VideoEncodingSpeed dropdown labels, scale %, rotation
     0/90/180/270, FPS choices, image quality, clamp-pow2 checkbox, max size,
     post-conversion action, template field, custom FFmpeg command toggle) — full matrix
     table per OutputType, plus global settings section (language selector,
     MaximumNumberOfSimultaneousConversions, exit-on-finish + delay, clipboard copy,
     DisplayPresetIcons, CheckUpgradeAtStartup, hardware acceleration Off/CUDA/AMF where it
     lives).
   - DiagnosticsWindow: log viewer refresh, copy/export buttons, Debug log format
     (timestamp, indent, error prefix, source file line?), DiagnosticsData ring behavior.
   - HelpWindow + UpgradeWindow: help onboarding content keys, upgrade flow (UpgradeService:
     version.xml feed URLs x64/x86 selection logic, semantic compare, MSI download to temp
     + progress, installer relaunch on exit + args, error paths), ApplicationTerminateArgs.

5. LOCALIZATION & STRING CATALOG
   - Full list of the ~25 locale resx files present (exact culture codes from Properties/
     dir listing).
   - Key catalog table for all user-facing strings actually referenced by code:
     ConversionState*/Error*/Settings*/Window*/Button*/ContextMenu* keys with English
     values from Resources.resx (complete list of keys whose values are user-facing,
     verbatim; state total count).
   - Helpers.GetSupportedCultures logic + how language is applied at runtime,
     "Conversion Archives" localized folder name source key, RTL handling (RightToLeft
     flow? document exact code).

6. GO/WAILS MODERNIZATION CONTRACT (derived requirements, clearly marked as blueprint)
   - Wails v2 SingleInstanceLock unique id + OnSecondInstanceLaunch coalescing mapped to
     the multi-launch problem Explorer causes with 500+ selections (one window, unified
     queue, batch window in ms).
   - Required CLI parity surface: --conversion-preset, --input-files, --version,
     --settings, --verbose + temp-list consumption/cleanup.
   - Taskbar progress API equivalent, CF_HDROP clipboard, CREATE_NO_WINDOW child process
     rule, event throttling (100ms flush) so 500 jobs don't flood IPC; named pipe
     \\.\pipe\FileConverterGoIPC mentioned in project rules; virtualized list requirement
     (500-5000 rows @60fps).

AFTER WRITING: re-open your document, verify zero forbidden lazy strings, verify every
0xNN error code literal found in Application.xaml.cs appears in your table, verify locale
count matches actual .resx files, and confirm you created nothing inside FileConverter/.
Return: output file path, total line count, flag count, error-code count, window count,
locale count, string key count, and any ambiguities you could not resolve from source.
```
