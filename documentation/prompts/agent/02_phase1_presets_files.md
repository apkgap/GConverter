# 02 — Phase 1 analyst 2/3: presets, settings XML & template engine

- Agent name: `sofia-mira-doc2-presets-files` (write scope, 131 tool calls)
- Produced: `documentation/specifications/02_PRESETS_AND_FILES.md` (final 536 lines after audit)

```text
You are AGENT 2 of a Phase-1 reverse-engineering swarm porting the legacy C# app
"File Converter" v2.2.0 to Go+Wails+React. Your job: read legacy source EXHAUSTIVELY and
write ONE specification document covering PRESET/SETTINGS DATA and the FILE-PATH/TEMPLATE
ENGINE.

WORKSPACE: C:/Users/akega/OneDrive/เดสก์ท็อป/code/gap-img
- Legacy code (STRICTLY READ-ONLY — never write/edit/build anything there): FileConverter/
- Your output file (the ONLY file you create): file-converter-go/docs/02_PRESETS_AND_FILES.md

TOOLING NOTES: Use the Read/Write/Grep/Glob tools (they handle the Unicode path). The bash
shell is mvdan/sh WITHOUT grep/sed/head; avoid shell text pipelines. If you must use bash,
quote paths and never modify FileConverter/. Settings.default.xml is ~2,117 lines: read it
in FULL via multiple offset reads.

ZERO-LAZINESS MANDATE (violations = failed build, rewrite required):
- No `TODO`, `FIXME`, `TBD`, `etc.`, `...` placeholders, "similar to above",
  "omitted for brevity" anywhere in your document.
- Every schema field, preset, token, and migration rule extracted VERBATIM with
  `file:line` references (paths relative to FileConverter/) so a Go engineer never has to
  read the C# again.
- Completeness over brevity: the preset catalog must contain EVERY preset, not examples.

READ IN FULL:
- FileConverter/Application/FileConverter/Settings.default.xml (ENTIRE file)
- FileConverter/Application/FileConverter/Settings.cs, PathHelpers.cs, XmlHelpers.cs,
  Registry.cs, IXmlSerializable.cs, Application.xaml.cs (settings load/init +
  --post-install-init path only, skim rest)
- FileConverter/Application/FileConverter/Services/ISettingsService.cs, SettingsService.cs,
  SettingsService.Migration.cs
- FileConverter/Application/FileConverter/ConversionPreset/ConversionPreset.cs +
  ConversionSettings.cs + ConversionSettingsOverride.cs + IConversionSettings.cs
  (data/serialization aspects; engine semantics owned by doc 01)
- FileConverter/Application/FileConverter/Version.cs
- FileConverter/Application/FileConverterExtension/PathHelpers.cs, XmlHelpers.cs,
  ConversionPresetReference.cs (the extension's cache file format)
- FileConverter/Application/FileConverterExtension/FileConverterExtension.cs — only
  LoadExtensionSettingsIfNecessary + settings-reading parts
- FileConverter/PresetSamples/To24fpsMp4.xml, To48kSampleRateWav.xml, ToLowBitrateMp3.xml
- FileConverter/version.xml and FileConverter/version (x86).xml
- FileConverter/Installer/Product.wxs — only registry components + Settings.default.xml
  packaging lines

WRITE file-converter-go/docs/02_PRESETS_AND_FILES.md with these sections (exact scope):

1. SETTINGS STORAGE TOPOLOGY
   - Exact file locations: Settings.default.xml (next to FileConverter.exe, resolved via
     PathHelpers.DefaultSettingsFilePath), %LOCALAPPDATA%\FileConverter\Settings.user.xml,
     Registry.xml, and any cache/temp files (UserSettingsTemporaryFilePath), created by
     whom when (SettingsService + PostInstallationInitialization).
   - FileConverterExtension reads: HKCU\Software\FileConverter values (Path,
     DisplayPresetIcons) with fallback behavior when key missing; who writes them
     (Product.wxs RegistryEntries component + PostInstallationInitialization).
   - Corrupt/missing user settings behavior: auto-delete + rebuild from default (exact code
     path + line refs); what happens when Settings.default.xml is missing (error log +
     shutdown).

2. XML SCHEMA v4 — EXACT STRUCTURE
   - Root element, attribute names, namespaces (xmlns:xsd/xsi), SerializationVersion
     attribute.
   - Full element/attribute grammar for: <ConversionPreset Name OutputType IsDefaultSettings
     /IsExternalPreset*>, <InputTypes>, <Settings Key Value>, <OutputFileNameTemplate>,
     <InputPostConversionAction> (enum serialized form), all other elements actually
     present — one table per element with type, required?, and C# property + line ref.
   - XmlHelpers.cs: exact serialization settings (indentation, encoding, root wrapping, how
     LoadFromFile/SaveToFile handle the "<TypeName>" root override, CDATA usage if any) and
     IXmlSerializable implementations (Settings.cs, ConversionPreset.cs) including custom
     ReadXml/WriteXml logic and attribute-vs-child-element decisions.
   - Registry.cs / Registry.xml schema (Entry key/value pairs, purpose, merge order with
     settings).
   - PresetSamples import/export XML format (what differs from full Settings file).

3. COMPLETE DEFAULT PRESET CATALOG
   - EVERY <ConversionPreset> in Settings.default.xml, in file order, as a table row per
     preset: exact Name (with Folder/Sub hierarchy preserved), OutputType, full InputTypes
     list, OutputFileNameTemplate, InputPostConversionAction, and EVERY
     <Settings Key="..." Value="..."/> pair. No grouping, no skipping. Number the rows so
     the total matches the actual count in the XML (state the count).
   - Preset hierarchy model: how `/`-delimited FullName maps to folders; GetPresetFromName
     exact lookup semantics; duplicate-name behavior; Clean()/Merge() rules (which settings
     get stripped per OutputType; how defaults merge with user overrides).

4. MIGRATIONS v1 -> v2 -> v3 -> v4
   - From SettingsService.Migration.cs: every rule per version step (renamed keys,
     structural changes, removed settings), trigger conditions (SerializationVersion
     value), error handling, line refs. Include Bitrate->AudioBitrate,
     Encoding->AudioEncodingMode and ALL other discovered renames/removals.

5. FILENAME TEMPLATE ENGINE (PathHelpers.cs, app project)
   - GenerateFilePathFromTemplate: order-of-operations walkthrough exactly as coded,
     covering EVERY token: (p)/(path), (f)/(filename), (F) (quoted?), (o)/(outputext),
     (i)/(inputext), (I), (p:d)/(p:documents), (p:m)/(p:music), (p:v)/(p:videos),
     (p:p)/(p:pictures), (d0)..(dN) and (D0)..(DN) ancestor indexing (document the exact
     index math like directories.Length - index - 1 and bounds/edge behavior), (n:i)
     numberIndex, (n:c) numberMax, (d:format) date tokens (regex, C# format strings, the
     '/'->'-' ':'->"'" sanitization), case-sensitivity of tokens, and unknown-token
     behavior.
   - GenerateUniquePath(path) and GenerateUniquePath(path, blacklist): exact " (2)"/" (3)"
     increment algorithm, interaction with existing files + reserved list, extension
     handling.
   - IsPathValid: exact regex/character rules (invalid chars, reserved names, drive
     prefixes, UNC).
   - CreateFolders, IsOnCDDrive, and any other PathHelpers utilities referenced by
     conversion flow.
   - DUPLICATION GOTCHA: compare Application/FileConverter/PathHelpers.cs vs
     Application/FileConverterExtension/PathHelpers.cs — document that they are
     near-duplicate files in two projects with the differences enumerated, plus XmlHelpers
     .cs duplication, so the Go port unifies them deliberately.

AFTER WRITING: re-open your document, verify zero forbidden lazy strings, verify the
preset-row count equals the count of <ConversionPreset> elements actually parsed from
Settings.default.xml, and confirm you created nothing inside FileConverter/. Return:
output file path, total line count, preset count, migration rules count, token count, and
any ambiguities you could not resolve from source.
```
